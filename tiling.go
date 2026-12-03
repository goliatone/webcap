package webcap

import (
	"context"
	"math"
)

const maxCaptureTiles = 10000

func tileLimits(req CaptureRequest) CaptureTileLimits {
	tile := effectiveTileOptions(req.Tile)
	scale := req.Viewport.ScaleFactor
	if scale <= 0 {
		scale = defaultScaleFactor
	}
	return CaptureTileLimits{
		MaxWidth:          tile.MaxWidth,
		MaxHeight:         tile.MaxHeight,
		MaxPixels:         tile.MaxPixels,
		MaxTargetPixels:   tile.MaxTargetPixels,
		MaxStitchedPixels: tile.MaxStitchedPixels,
		Overlap:           tile.Overlap,
		ScaleFactor:       scale,
	}
}

func normalizeTileTarget(bounds Bounds) Bounds {
	left := math.Floor(bounds.X)
	top := math.Floor(bounds.Y)
	right := math.Ceil(bounds.X + bounds.Width)
	bottom := math.Ceil(bounds.Y + bounds.Height)
	if right <= left {
		right = left + 1
	}
	if bottom <= top {
		bottom = top + 1
	}
	return Bounds{X: left, Y: top, Width: right - left, Height: bottom - top}
}

func scaledPixels(width, height, scale float64) int64 {
	if scale <= 0 {
		scale = defaultScaleFactor
	}
	pixels := math.Ceil(width*scale) * math.Ceil(height*scale)
	if math.IsNaN(pixels) || pixels >= float64(math.MaxInt64) {
		return math.MaxInt64
	}
	return int64(pixels)
}

func targetExceedsLimits(target Bounds, limits CaptureTileLimits) bool {
	if target.Width > float64(limits.MaxWidth) || target.Height > float64(limits.MaxHeight) {
		return true
	}
	targetPixels := scaledPixels(target.Width, target.Height, limits.ScaleFactor)
	return targetPixels > limits.MaxPixels || targetPixels > limits.MaxTargetPixels
}

func planTiles(ctx context.Context, target Bounds, options CaptureTileOptions, scale float64) (*CaptureTiling, error) {
	if err := ctx.Err(); err != nil {
		return nil, wrapCaptureError("plan_tiles", err)
	}
	options = effectiveTileOptions(options)
	target = normalizeTileTarget(target)
	if scale <= 0 {
		scale = defaultScaleFactor
	}
	limits := CaptureTileLimits{
		MaxWidth:          options.MaxWidth,
		MaxHeight:         options.MaxHeight,
		MaxPixels:         options.MaxPixels,
		MaxTargetPixels:   options.MaxTargetPixels,
		MaxStitchedPixels: options.MaxStitchedPixels,
		Overlap:           options.Overlap,
		ScaleFactor:       scale,
	}
	if scaledPixels(target.Width, target.Height, scale) > limits.MaxTargetPixels {
		return nil, newOversizeError("plan_tiles", "", target, limits, OversizePolicyTile)
	}
	if options.Stitch {
		if err := validateStitchedBudget(target, scale, options.MaxStitchedPixels); err != nil {
			return nil, err
		}
	}

	overlap := float64(options.Overlap)
	minWidth := math.Min(target.Width, overlap+1)
	minHeight := math.Min(target.Height, overlap+1)
	if scaledPixels(minWidth, minHeight, scale) > limits.MaxPixels {
		return nil, newCaptureError(CodeOversize, "plan_tiles", "tile pixel budget cannot fit the requested scale and overlap", nil).
			WithMetadata("target_bounds", target).
			WithMetadata("limits", limits)
	}
	maxWidth, maxHeight := tileDimensions(target, limits, minWidth, minHeight)
	stepX := math.Max(1, maxWidth-overlap)
	stepY := math.Max(1, maxHeight-overlap)

	count := tileGridCount(target, maxWidth, maxHeight, overlap)
	if !(count <= maxCaptureTiles) {
		return nil, newCaptureError(CodeOversize, "plan_tiles", "capture requires too many tiles", nil).
			WithMetadata("tile_count", count).
			WithMetadata("max_tiles", maxCaptureTiles).
			WithMetadata("target_bounds", target).
			WithMetadata("limits", limits)
	}
	tiles := make([]CaptureTile, 0, int(count))
	index := 0
	for row, y := 0, target.Y; y < target.Y+target.Height; row, y = row+1, y+stepY {
		sourceTop := y
		sourceBottom := math.Min(target.Y+target.Height, y+maxHeight)
		for column, x := 0, target.X; x < target.X+target.Width; column, x = column+1, x+stepX {
			if err := ctx.Err(); err != nil {
				return nil, wrapCaptureError("plan_tiles", err)
			}
			sourceLeft := x
			sourceRight := math.Min(target.X+target.Width, x+maxWidth)
			source := Bounds{
				X:      sourceLeft,
				Y:      sourceTop,
				Width:  sourceRight - sourceLeft,
				Height: sourceBottom - sourceTop,
			}
			if source.Width <= 0 || source.Height <= 0 {
				return nil, newCaptureError(CodeValidation, "plan_tiles", "planned tile has non-positive bounds", nil)
			}
			if scaledPixels(source.Width, source.Height, scale) > limits.MaxPixels {
				return nil, newCaptureError(CodeOversize, "plan_tiles", "planned tile exceeds max_pixels", nil).
					WithMetadata("tile_bounds", source).
					WithMetadata("limits", limits)
			}
			dest := Bounds{
				X:      math.Max(sourceLeft, target.X) - target.X,
				Y:      math.Max(sourceTop, target.Y) - target.Y,
				Width:  source.Width,
				Height: source.Height,
			}
			if options.Overlap > 0 {
				if column > 0 {
					dest.X += float64(options.Overlap)
					dest.Width -= float64(options.Overlap)
				}
				if row > 0 {
					dest.Y += float64(options.Overlap)
					dest.Height -= float64(options.Overlap)
				}
			}
			if dest.Width <= 0 || dest.Height <= 0 {
				return nil, newCaptureError(CodeValidation, "plan_tiles", "planned tile has non-positive stitched destination bounds", nil)
			}
			tiles = append(tiles, CaptureTile{
				Index:             index,
				Row:               row,
				Column:            column,
				SourceBounds:      source,
				DestinationBounds: &dest,
				Status:            CaptureTilePending,
			})
			index++
			if sourceRight >= target.X+target.Width {
				break
			}
		}
		if sourceBottom >= target.Y+target.Height {
			break
		}
	}

	return &CaptureTiling{
		Status:       CaptureTilingComplete,
		TargetBounds: target,
		Limits:       limits,
		TileCount:    len(tiles),
		Tiles:        tiles,
	}, nil
}

func tileSpanForPixelBudget(otherSpan float64, limits CaptureTileLimits) float64 {
	deviceSpan := math.Ceil(otherSpan * limits.ScaleFactor)
	maxDeviceSpan := math.Floor(float64(limits.MaxPixels) / deviceSpan)
	return math.Floor(maxDeviceSpan / limits.ScaleFactor)
}

func tileDimensions(target Bounds, limits CaptureTileLimits, minWidth, minHeight float64) (float64, float64) {
	width := math.Min(target.Width, float64(limits.MaxWidth))
	height := math.Min(target.Height, float64(limits.MaxHeight))
	if scaledPixels(width, height, limits.ScaleFactor) <= limits.MaxPixels {
		return width, height
	}

	wide := math.Min(width, tileSpanForPixelBudget(minHeight, limits))
	tall := math.Min(height, tileSpanForPixelBudget(minWidth, limits))
	balanced := math.Floor(math.Floor(math.Sqrt(float64(limits.MaxPixels))) / limits.ScaleFactor)
	balancedWidth := math.Min(width, math.Max(minWidth, balanced))
	pairs := [3][2]float64{
		{wide, math.Min(height, tileSpanForPixelBudget(wide, limits))},
		{math.Min(width, tileSpanForPixelBudget(tall, limits)), tall},
		{balancedWidth, math.Min(height, tileSpanForPixelBudget(balancedWidth, limits))},
	}
	overlap := float64(limits.Overlap)
	best, bestCount := pairs[0], math.Inf(1)
	for _, pair := range pairs {
		if count := tileGridCount(target, pair[0], pair[1], overlap); count < bestCount {
			best, bestCount = pair, count
		}
	}
	return best[0], best[1]
}

func tileGridCount(target Bounds, width, height, overlap float64) float64 {
	columns := 1 + math.Ceil((target.Width-width)/math.Max(1, width-overlap))
	rows := 1 + math.Ceil((target.Height-height)/math.Max(1, height-overlap))
	return columns * rows
}

func validateStitchedBudget(target Bounds, scale float64, budget int64) error {
	if scaledPixels(target.Width, target.Height, scale) <= budget {
		return nil
	}
	return newCaptureError(CodeOversize, "stitch_tiles", "stitched output exceeds max_stitched_pixels", nil).
		WithMetadata("target_bounds", target).
		WithMetadata("max_stitched_pixels", budget)
}
