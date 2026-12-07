package main

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

func TestCompareScenesEmitsOnlyChangedPixels(t *testing.T) {
	base, head, out := t.TempDir(), t.TempDir(), t.TempDir()
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for _, scene := range scenes {
		if err := writePNG(filepath.Join(base, scene.name+".png"), img); err != nil {
			t.Fatal(err)
		}
		after := image.NewNRGBA(img.Bounds())
		if scene.name == "command-palette" {
			after.SetNRGBA(1, 1, color.NRGBA{R: 8, A: 255})
		}
		if err := writePNG(filepath.Join(head, scene.name+".png"), after); err != nil {
			t.Fatal(err)
		}
	}
	if err := compareScenes(base, head, out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "manage-library-picker.png")); !os.IsNotExist(err) {
		t.Fatalf("unchanged scene has a diff: %v", err)
	}
	diff, err := readPNG(filepath.Join(out, "command-palette.png"))
	if err != nil {
		t.Fatal(err)
	}
	if !equalPixel(diff.At(1, 1), color.NRGBA{R: 255, B: 180, A: 255}) ||
		!equalPixel(diff.At(0, 0), color.NRGBA{A: 255}) {
		t.Fatalf("diff pixels: changed=%v unchanged=%v", diff.At(1, 1), diff.At(0, 0))
	}
	if _, err := os.Stat(filepath.Join(out, "complete.txt")); err != nil {
		t.Fatal(err)
	}
}
