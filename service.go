package webcap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

type Engine interface {
	Name() string
	Capture(ctx context.Context, req CaptureRequest) (EngineResult, error)
}

type CaptureService interface {
	CaptureArtifact(ctx context.Context, req CaptureRequest) (CaptureArtifact, error)
	Capture(ctx context.Context, req CaptureRequest) (CaptureResult, error)
	CaptureBatch(ctx context.Context, manifest Manifest, outputDir string) (BatchResult, error)
}

type Service struct {
	engine       Engine
	now          func() time.Time
	workflow     WorkflowOptions
	semanticDiff SemanticDiffOptions
}

func NewService(engine Engine) *Service {
	return NewServiceWithOptions(engine, Options{})
}

func NewServiceWithOptions(engine Engine, opts Options) *Service {
	now := opts.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{
		engine:       engine,
		now:          now,
		workflow:     opts.Workflow.normalized(),
		semanticDiff: opts.SemanticDiff.normalized(),
	}
}

func (s *Service) CaptureArtifact(ctx context.Context, req CaptureRequest) (CaptureArtifact, error) {
	if s == nil || s.engine == nil {
		return CaptureArtifact{}, newCaptureError(CodeCapture, "capture_artifact", "webcap engine is not configured", nil)
	}
	normalized, err := NormalizeCaptureRequest(req)
	if err != nil {
		return CaptureArtifact{}, err
	}
	result, err := s.engine.Capture(ctx, normalized)
	if err != nil {
		return CaptureArtifact{}, err
	}
	return result.Artifact, nil
}

func (s *Service) Capture(ctx context.Context, req CaptureRequest) (CaptureResult, error) {
	if s == nil || s.engine == nil {
		return CaptureResult{}, newCaptureError(CodeCapture, "capture", "webcap engine is not configured", nil)
	}
	normalized, err := NormalizeCaptureRequest(req)
	if err != nil {
		return CaptureResult{}, err
	}
	resolved, outputBaseName, outputGenerated, err := ResolvePersistedPaths(normalized, "")
	if err != nil {
		return CaptureResult{}, wrapCaptureError("resolve_output_paths", err)
	}

	engineResult, err := s.engine.Capture(ctx, resolved)
	var partialErr *PartialCaptureError
	if err != nil && !errors.As(err, &partialErr) {
		return CaptureResult{}, wrapCaptureError("capture", err)
	}

	if engineResult.Tiling != nil {
		return s.persistTiledCapture(ctx, resolved, outputBaseName, outputGenerated, engineResult, partialErr)
	}
	if err := writeFile(resolved.OutputPath, engineResult.Artifact.Bytes); err != nil {
		return CaptureResult{}, wrapCaptureError("write_image", err)
	}
	result := s.captureResult(resolved, outputBaseName, outputGenerated, engineResult)
	if err := writeCaptureMetadata(result); err != nil {
		return CaptureResult{}, err
	}
	if partialErr != nil {
		partial := *partialErr
		return result, partial.WithResult(result)
	}
	return result, nil
}

func (s *Service) captureResult(resolved CaptureRequest, outputBaseName string, outputGenerated bool, engineResult EngineResult) CaptureResult {
	result := CaptureResult{
		OutputPath:     resolved.OutputPath,
		MetadataPath:   resolved.MetadataPath,
		ByteSize:       captureByteSize(engineResult),
		Artifact:       engineResult.Artifact,
		CapturedAt:     engineResult.Timing.CapturedAt,
		Engine:         s.engine.Name(),
		Browser:        engineResult.Browser,
		Timing:         engineResult.Timing,
		Warnings:       cloneWarnings(engineResult.Warnings),
		Guards:         cloneGuardOutcomes(engineResult.Guards),
		Tiling:         engineResult.Tiling,
		Normalization:  resolved.Normalization(outputGenerated, outputBaseName, filepath.Dir(resolved.OutputPath)),
		ResolvedConfig: resolved.Redacted(),
	}
	if result.Tiling != nil {
		result.Tiling.MetadataPath = resolved.MetadataPath
		result.Warnings = append(result.Warnings, result.Tiling.Warnings...)
		if result.Tiling.StitchedPath != "" {
			result.OutputPath = result.Tiling.StitchedPath
			if info, statErr := os.Stat(result.OutputPath); statErr == nil {
				result.ByteSize = int(info.Size())
			}
		}
	}
	if result.CapturedAt.IsZero() {
		result.CapturedAt = s.now()
	}

	return result
}

func writeCaptureMetadata(result CaptureResult) error {
	return writeCaptureMetadataAt(result.MetadataPath, result)
}

func writeCaptureMetadataAt(path string, result CaptureResult) error {
	if path == "" {
		return nil
	}
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return wrapCaptureError("marshal_metadata", err)
	}
	return wrapCaptureError("write_metadata", writeFile(path, append(encoded, '\n')))
}

func captureByteSize(engineResult EngineResult) int {
	if engineResult.Tiling == nil {
		return len(engineResult.Artifact.Bytes)
	}
	total := 0
	for _, tile := range engineResult.Tiling.Tiles {
		if tile.Status == CaptureTileCompleted {
			total += tile.ByteSize
		}
	}
	return total
}

func persistTiles(stagedOutput, outputPath string, tiling *CaptureTiling) *PartialCaptureError {
	var partial *PartialCaptureError
	tiling.CompletedCount, tiling.FailedCount = 0, 0
	tiling.TileCount = len(tiling.Tiles)
	for idx := range tiling.Tiles {
		tile := &tiling.Tiles[idx]
		if tile.Status == CaptureTileFailed {
			tiling.FailedCount++
		}
		if tile.Status != CaptureTileCompleted {
			continue
		}
		payload := tile.Bytes
		tile.Bytes, tile.ByteSize, tile.OutputPath = nil, 0, ""
		if partial != nil {
			tile.Status = CaptureTilePending
			continue
		}
		path := tileOutputPath(stagedOutput, tile.Index)
		err := checkCaptureFile(tileOutputPath(outputPath, tile.Index))
		if err == nil {
			err = writeFile(path, payload)
		}
		if err != nil {
			tile.Status, tile.Error = CaptureTileFailed, err.Error()
			tiling.FailedCount++
			partial = &PartialCaptureError{
				Operation: "write_tiles", FailedTileIndex: tile.Index,
				CompletedCount: tiling.CompletedCount, TotalCount: tiling.TileCount, Err: err,
			}
			continue
		}
		tile.OutputPath, tile.ByteSize = path, len(payload)
		tiling.CompletedCount++
	}
	if tiling.FailedCount > 0 {
		tiling.Status = CaptureTilingPartial
	}
	return partial
}

func tileOutputPath(outputPath string, index int) string {
	ext := filepath.Ext(outputPath)
	if ext == "" {
		ext = "." + defaultImageFormat
	}
	base := outputPath[:len(outputPath)-len(filepath.Ext(outputPath))]
	return base + ".tile-" + leftPadInt(index, 4) + ext
}

func leftPadInt(value, width int) string {
	raw := strconv.Itoa(value)
	for len(raw) < width {
		raw = "0" + raw
	}
	return raw
}

func stitchTiles(outputPath string, tiling *CaptureTiling) error {
	if tiling == nil {
		return nil
	}
	scale := tiling.Limits.ScaleFactor
	if scale <= 0 {
		scale = defaultScaleFactor
	}
	dst := image.NewRGBA(image.Rect(0, 0, int(tiling.TargetBounds.Width*scale), int(tiling.TargetBounds.Height*scale)))
	for _, tile := range tiling.Tiles {
		if tile.Status != CaptureTileCompleted || tile.OutputPath == "" {
			continue
		}
		payload, err := os.ReadFile(tile.OutputPath)
		if err != nil {
			return wrapCaptureError("stitch_read_tile", err)
		}
		img, err := png.Decode(bytes.NewReader(payload))
		if err != nil {
			return wrapCaptureError("stitch_decode_tile", err)
		}
		dest := tile.SourceBounds
		if tile.DestinationBounds != nil {
			dest = *tile.DestinationBounds
		}
		destRect := image.Rect(int(dest.X*scale), int(dest.Y*scale), int((dest.X+dest.Width)*scale), int((dest.Y+dest.Height)*scale))
		sourcePoint := image.Point{}
		if tile.DestinationBounds != nil {
			sourcePoint = image.Point{
				X: destRect.Min.X - int((tile.SourceBounds.X-tiling.TargetBounds.X)*scale),
				Y: destRect.Min.Y - int((tile.SourceBounds.Y-tiling.TargetBounds.Y)*scale),
			}
		}
		if err := drawStitchedTile(dst, destRect, img, sourcePoint); err != nil {
			return err.WithMetadata("tile_index", tile.Index)
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return wrapCaptureError("stitch_encode", err)
	}
	if err := writeFile(outputPath, out.Bytes()); err != nil {
		return err
	}
	tiling.StitchedPath = outputPath
	return nil
}

func drawStitchedTile(dst *image.RGBA, dest image.Rectangle, src image.Image, start image.Point) *Error {
	if dest.Empty() {
		return nil
	}
	start = start.Add(src.Bounds().Min)
	if !start.In(src.Bounds()) {
		return newCaptureError(CodeCapture, "stitch_tiles", "tile crop starts outside its image", nil)
	}
	copied := dest.Intersect(image.Rectangle{Min: dest.Min, Max: dest.Min.Add(src.Bounds().Max.Sub(start))})
	if dest.Dx()-copied.Dx() > 1 || dest.Dy()-copied.Dy() > 1 {
		return newCaptureError(CodeCapture, "stitch_tiles", "tile image does not match its planned bounds", nil)
	}
	draw.Draw(dst, copied, src, start, draw.Src)
	// Chrome rounds a fractional-scale clip independently from the stitched grid.
	if copied.Max.X < dest.Max.X {
		column := image.Rect(copied.Max.X, copied.Min.Y, dest.Max.X, copied.Max.Y)
		draw.Draw(dst, column, dst, image.Pt(copied.Max.X-1, copied.Min.Y), draw.Src)
	}
	if copied.Max.Y < dest.Max.Y {
		row := image.Rect(dest.Min.X, copied.Max.Y, dest.Max.X, dest.Max.Y)
		draw.Draw(dst, row, dst, image.Pt(dest.Min.X, copied.Max.Y-1), draw.Src)
	}
	return nil
}

func (s *Service) CaptureBatch(ctx context.Context, manifest Manifest, outputDir string) (BatchResult, error) {
	requests, err := manifest.Requests(outputDir)
	if err != nil {
		return BatchResult{}, err
	}
	results := make([]CaptureResult, 0, len(requests))
	for _, req := range requests {
		result, err := s.Capture(ctx, req)
		if err != nil {
			var partialErr *PartialCaptureError
			if errors.As(err, &partialErr) && partialErr.Result != nil {
				results = append(results, *partialErr.Result)
				return BatchResult{Results: results}, err
			}
			return BatchResult{Results: results}, err
		}
		results = append(results, result)
	}
	return BatchResult{Results: results}, nil
}

func writeFile(path string, payload []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return newCaptureError(CodeWrite, "write_file", "create output directory failed", err)
	}
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		return newCaptureError(CodeWrite, "write_file", "write output file failed", err)
	}
	return nil
}
