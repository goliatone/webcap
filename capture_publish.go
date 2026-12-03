package webcap

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

func (s *Service) persistTiledCapture(ctx context.Context, req CaptureRequest, baseName string, generated bool, captured EngineResult, partial *PartialCaptureError) (CaptureResult, error) {
	tiling := *captured.Tiling
	tiling.Tiles = slices.Clone(tiling.Tiles)
	captured.Tiling = &tiling
	options := effectiveTileOptions(req.Tile)
	if options.Stitch && partial == nil {
		if err := validateStitchedBudget(tiling.TargetBounds, tiling.Limits.ScaleFactor, options.MaxStitchedPixels); err != nil {
			return CaptureResult{}, err
		}
	}

	dir := filepath.Dir(req.OutputPath)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return CaptureResult{}, wrapCaptureError("stage_tiles", err)
	}
	stage, err := os.MkdirTemp(dir, ".webcap-capture-")
	if err != nil {
		return CaptureResult{}, wrapCaptureError("stage_tiles", err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(stage)
		}
	}()
	stagedOutput := filepath.Join(stage, filepath.Base(req.OutputPath))
	if partial != nil {
		copy := *partial
		partial = &copy
	}
	if writeErr := persistTiles(stagedOutput, req.OutputPath, &tiling); writeErr != nil {
		if partial != nil {
			writeErr.Err = errors.Join(writeErr.Err, partial.Err)
		}
		partial = writeErr
	}
	var finalizationErr error
	if options.Stitch && partial == nil && tiling.Status == CaptureTilingComplete {
		finalizationErr = stitchTiles(stagedOutput, &tiling)
	}

	result := s.captureResult(req, baseName, generated, captured)
	result.OutputPath = stagedOutput
	if finalizationErr == nil {
		published, err := commitTiledCapture(ctx, req, result, partial != nil)
		if err == nil {
			if partial != nil {
				return published, partial.WithResult(published)
			}
			return published, nil
		}
		finalizationErr = err
	}
	keep = true
	return recoverTiledCapture(result, partial, finalizationErr)
}

func commitTiledCapture(ctx context.Context, req CaptureRequest, staged CaptureResult, partial bool) (CaptureResult, error) {
	release, err := lockCaptureDirectory(ctx, filepath.Dir(req.OutputPath))
	if err != nil {
		return CaptureResult{}, wrapCaptureError("publish_capture", err)
	}
	defer release()
	if partial && (hasPublishedCaptureFile(req.OutputPath) || hasPublishedCaptureFile(req.MetadataPath)) {
		return CaptureResult{}, newCaptureError(CodeWrite, "publish_capture", "kept the previous capture and saved the incomplete attempt separately", nil)
	}

	published := staged
	published.OutputPath = req.OutputPath
	tiling := *staged.Tiling
	tiling.Tiles = slices.Clone(tiling.Tiles)
	published.Tiling = &tiling
	updateCaptureMetadataPath(&published, req.MetadataPath)
	files := make([]capturePublication, 0, len(tiling.Tiles)+2)
	stitchProduced := tiling.StitchedPath != ""
	for i := range tiling.Tiles {
		tile := &tiling.Tiles[i]
		if tile.OutputPath == "" {
			continue
		}
		if stitchProduced && req.Tile.CleanupTiles {
			tile.OutputPath = ""
			continue
		}
		destination := tileOutputPath(req.OutputPath, tile.Index)
		files = append(files, capturePublication{staged: tile.OutputPath, destination: destination})
		tile.OutputPath = destination
	}
	if stitchProduced {
		files = append(files, capturePublication{staged: tiling.StitchedPath, destination: req.OutputPath})
		tiling.StitchedPath = req.OutputPath
	}
	metadata, cleanup, err := stageCaptureSidecar(published)
	if err != nil {
		return CaptureResult{}, wrapCaptureError("write_metadata", err)
	}
	defer cleanup()
	// The sidecar is published last so it always describes the installed files.
	files = append(files, capturePublication{staged: metadata, destination: req.MetadataPath})
	if err := publishCaptureFiles(files); err != nil {
		return CaptureResult{}, wrapCaptureError("publish_capture", err)
	}
	return published, nil
}

func recoverTiledCapture(result CaptureResult, partial *PartialCaptureError, cause error) (CaptureResult, error) {
	if partial == nil {
		partial = &PartialCaptureError{
			Operation: "finalize_capture", FailedTileIndex: -1,
			CompletedCount: result.Tiling.CompletedCount, TotalCount: result.Tiling.TileCount,
		}
		if captureErr, ok := errors.AsType[*Error](cause); ok {
			partial.Operation = captureErr.Operation
		}
	}
	partial.Err = errors.Join(partial.Err, cause)
	result.Warnings = append(result.Warnings, CaptureWarning{Code: "tiled_capture_recovered", Message: cause.Error()})
	updateCaptureMetadataPath(&result, result.OutputPath+".json")
	if err := writeCaptureMetadata(result); err != nil {
		updateCaptureMetadataPath(&result, "")
		result.Warnings = append(result.Warnings, CaptureWarning{
			Code: "partial_capture_metadata_unavailable", Message: "could not persist recovery capture metadata",
		})
		partial.Err = errors.Join(partial.Err, err)
	}
	return result, partial.WithResult(result)
}

func updateCaptureMetadataPath(result *CaptureResult, path string) {
	result.MetadataPath = path
	result.Tiling.MetadataPath = path
}

func stageCaptureSidecar(result CaptureResult) (string, func(), error) {
	parent := filepath.Dir(result.MetadataPath)
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return "", nil, err
	}
	dir, err := os.MkdirTemp(parent, ".webcap-sidecar-")
	if err != nil {
		return "", nil, err
	}
	path := filepath.Join(dir, "capture.json")
	cleanup := func() {
		if !captureFileExists(path + ".previous") {
			_ = os.RemoveAll(dir)
		}
	}
	if err := writeCaptureMetadataAt(path, result); err != nil {
		cleanup()
		return "", nil, err
	}
	return path, cleanup, nil
}

type capturePublication struct {
	staged, destination string
	backedUp, installed bool
}

func publishCaptureFiles(files []capturePublication) error {
	destinations := make(map[string]struct{}, len(files))
	for _, file := range files {
		path, err := filepath.Abs(file.destination)
		if err != nil {
			return err
		}
		parent, err := filepath.EvalSymlinks(filepath.Dir(path))
		if err != nil {
			return err
		}
		path = filepath.Join(parent, filepath.Base(path))
		if _, duplicate := destinations[path]; duplicate {
			return fmt.Errorf("capture files share destination %q", path)
		}
		destinations[path] = struct{}{}
		if err := checkCaptureFile(path); err != nil {
			return err
		}
	}
	for i := range files {
		if err := files[i].install(); err != nil {
			for j := i; j >= 0; j-- {
				err = errors.Join(err, files[j].rollback())
			}
			return err
		}
	}
	for _, file := range files {
		if file.backedUp {
			_ = os.Remove(file.staged + ".previous")
		}
	}
	return nil
}

func (f *capturePublication) install() error {
	if err := checkCaptureFile(f.destination); err != nil {
		return err
	}
	if captureFileExists(f.destination) {
		if err := os.Rename(f.destination, f.staged+".previous"); err != nil {
			return err
		}
		f.backedUp = true
	}
	if err := os.Rename(f.staged, f.destination); err != nil {
		return err
	}
	f.installed = true
	return nil
}

func (f *capturePublication) rollback() error {
	if f.installed {
		if err := os.Rename(f.destination, f.staged); err != nil {
			return err
		}
	}
	if f.backedUp {
		return os.Rename(f.staged+".previous", f.destination)
	}
	return nil
}

func captureFileExists(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, os.ErrNotExist)
}

func hasPublishedCaptureFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func checkCaptureFile(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("capture destination %q is not a regular file", path)
	}
	return nil
}
