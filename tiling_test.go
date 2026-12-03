package webcap

import (
	"context"
	"errors"
	"testing"
)

func TestPlanTilesExactMultipleAndRemainder(t *testing.T) {
	tiling, err := planTiles(t.Context(), Bounds{Width: 250, Height: 120}, CaptureTileOptions{
		MaxWidth:          100,
		MaxHeight:         50,
		MaxPixels:         10000,
		MaxTargetPixels:   100000,
		MaxStitchedPixels: 100000,
	}, 1)
	if err != nil {
		t.Fatalf("planTiles returned error: %v", err)
	}
	if tiling.TileCount != 9 {
		t.Fatalf("unexpected tile count: %d", tiling.TileCount)
	}
	last := tiling.Tiles[len(tiling.Tiles)-1]
	if last.Row != 2 || last.Column != 2 || last.SourceBounds.Width != 50 || last.SourceBounds.Height != 20 {
		t.Fatalf("unexpected last tile: %+v", last)
	}
}

func TestPlanTilesNormalizesFractionalBounds(t *testing.T) {
	tiling, err := planTiles(t.Context(), Bounds{X: 1.2, Y: 2.8, Width: 10.1, Height: 12.2}, CaptureTileOptions{}, 1)
	if err != nil {
		t.Fatalf("planTiles returned error: %v", err)
	}
	target := tiling.TargetBounds
	if target.X != 1 || target.Y != 2 || target.Width != 11 || target.Height != 13 {
		t.Fatalf("unexpected normalized target: %+v", target)
	}
}

func TestPlanTilesOverlapCropsDestinationBounds(t *testing.T) {
	tiling, err := planTiles(t.Context(), Bounds{Width: 180, Height: 80}, CaptureTileOptions{
		MaxWidth:          100,
		MaxHeight:         80,
		MaxPixels:         10000,
		MaxTargetPixels:   100000,
		MaxStitchedPixels: 100000,
		Overlap:           20,
	}, 1)
	if err != nil {
		t.Fatalf("planTiles returned error: %v", err)
	}
	if tiling.TileCount != 2 {
		t.Fatalf("unexpected tile count: %d", tiling.TileCount)
	}
	second := tiling.Tiles[1]
	if second.SourceBounds.X != 80 || second.SourceBounds.Width != 100 {
		t.Fatalf("unexpected source bounds: %+v", second.SourceBounds)
	}
	if second.DestinationBounds == nil || second.DestinationBounds.X != 100 || second.DestinationBounds.Width != 80 {
		t.Fatalf("unexpected destination bounds: %+v", second.DestinationBounds)
	}
}

func TestPlanTilesRejectsScaledTargetPixels(t *testing.T) {
	_, err := planTiles(t.Context(), Bounds{Width: 100, Height: 100}, CaptureTileOptions{
		MaxWidth:          100,
		MaxHeight:         100,
		MaxPixels:         100000,
		MaxTargetPixels:   39999,
		MaxStitchedPixels: 100000,
	}, 2)
	if err == nil {
		t.Fatal("expected scaled target pixel limit error")
	}
}

func TestTargetExceedsLimitsUsesDimensionsAndScale(t *testing.T) {
	limits := CaptureTileLimits{MaxWidth: 100, MaxHeight: 100, MaxTargetPixels: 10000, ScaleFactor: 1}
	if !targetExceedsLimits(Bounds{Width: 101, Height: 50}, limits) {
		t.Fatal("expected width limit to trigger")
	}
	limits = CaptureTileLimits{MaxWidth: 100, MaxHeight: 100, MaxTargetPixels: 39999, ScaleFactor: 2}
	if !targetExceedsLimits(Bounds{Width: 100, Height: 100}, limits) {
		t.Fatal("expected scaled pixel limit to trigger")
	}
}

func TestTargetExceedsLimitsUsesMaxPixelsBudget(t *testing.T) {
	limits := CaptureTileLimits{
		MaxWidth:        DefaultTileMaxWidth,
		MaxHeight:       DefaultTileMaxHeight,
		MaxPixels:       DefaultTileMaxPixels,
		MaxTargetPixels: DefaultTileMaxTargetPixels,
		ScaleFactor:     2,
	}
	target := Bounds{Width: 6000, Height: 3000}
	if !targetExceedsLimits(target, limits) {
		t.Fatal("expected max_pixels to trigger oversize preflight")
	}
}

func TestPlanTilesSplitsToDevicePixelBudget(t *testing.T) {
	tests := []struct {
		name    string
		target  Bounds
		scale   float64
		limit   int64
		overlap int
	}{
		{"height split", Bounds{Width: 320, Height: 646}, 1, 100_000, 0},
		{"both axes at device scale", Bounds{X: 12, Y: 8, Width: 300, Height: 330}, 2, 16_000, 20},
		{"narrow target with overlap", Bounds{Width: 5, Height: 60}, 1, 75, 10},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := planTiles(t.Context(), tc.target, CaptureTileOptions{MaxPixels: tc.limit, Overlap: tc.overlap}, tc.scale)
			if err != nil || len(plan.Tiles) < 2 {
				t.Fatalf("expected a split within the pixel budget, got %v", err)
			}
			var area float64
			for _, tile := range plan.Tiles {
				src, dst := tile.SourceBounds, tile.DestinationBounds
				if scaledPixels(src.Width, src.Height, tc.scale) > tc.limit || dst.Width <= 0 || dst.Height <= 0 {
					t.Fatalf("invalid tile: %+v", tile)
				}
				area += dst.Width * dst.Height
			}
			if area != tc.target.Width*tc.target.Height {
				t.Fatalf("destination tiles cover %v CSS pixels", area)
			}
		})
	}
}

func TestPlanTilesRejectsBudgetTooSmallForOverlap(t *testing.T) {
	_, err := planTiles(t.Context(), Bounds{Width: 80, Height: 80}, CaptureTileOptions{MaxPixels: 64, Overlap: 10}, 1)
	if err == nil {
		t.Fatal("expected a tiled budget too small to advance to fail")
	}
}

func TestPlanTilesRejectsExcessiveCardinalityBeforeAllocation(t *testing.T) {
	plan, err := planTiles(t.Context(), Bounds{Width: 32000, Height: 16000}, CaptureTileOptions{MaxPixels: 1}, 1)
	captureErr, ok := errors.AsType[*Error](err)
	if plan != nil || !ok || captureErr.Code != CodeOversize || captureErr.Metadata["tile_count"] != float64(512000000) ||
		captureErr.Metadata["max_tiles"] != maxCaptureTiles {
		t.Fatalf("expected bounded planning to reject the grid, got %v", err)
	}
}

func TestPlanTilesHonorsCanceledRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	plan, err := planTiles(ctx, Bounds{Width: 300, Height: 200}, CaptureTileOptions{MaxPixels: 1}, 1)
	if plan != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("a canceled request should return without a plan, got %v", err)
	}
}
