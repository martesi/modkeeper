package main

import (
	"encoding/json"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

func TestCompareScenesEmitsOnlyChangedPixels(t *testing.T) {
	base, head, out := t.TempDir(), t.TempDir(), t.TempDir()
	img := image.NewNRGBA(image.Rect(0, 0, 6, 4))
	for _, scene := range scenes {
		after := image.NewNRGBA(img.Bounds())
		if scene == "library" {
			after.SetNRGBA(1, 1, color.NRGBA{R: 8, A: 255})
		} else if scene == "manage-library-picker" {
			// A changed toolbar behind the modal must not generate a picker report.
			after.SetNRGBA(5, 3, color.NRGBA{R: 8, A: 255})
		}
		region := image.Rect(0, 0, 2, 2)
		writeTestCapture(t, base, scene, img, region)
		writeTestCapture(t, head, scene, after, region)
	}
	if err := compareScenes(base, head, out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "reviews", "manage-library-picker-review.png")); !os.IsNotExist(err) {
		t.Fatalf("unchanged scene has a review: %v", err)
	}
	diff, err := readPNG(filepath.Join(out, "frames", "library", "diff.png"))
	if err != nil {
		t.Fatal(err)
	}
	if !equalPixel(diff.At(1, 1), color.NRGBA{R: 255, B: 180, A: 255}) ||
		!equalPixel(diff.At(0, 0), color.NRGBA{A: 255}) {
		t.Fatalf("diff pixels: changed=%v unchanged=%v", diff.At(1, 1), diff.At(0, 0))
	}
	sheet, err := readPNG(filepath.Join(out, "reviews", "library-review.png"))
	if err != nil {
		t.Fatal(err)
	}
	if sheet.Bounds().Size() != image.Pt(22, 2) || !equalPixel(sheet.At(11, 1), color.NRGBA{R: 8, A: 255}) {
		t.Fatalf("after panel not cropped and aligned: %v, %v", sheet.Bounds(), sheet.At(11, 1))
	}
	if _, err := os.Stat(filepath.Join(out, "complete.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestCompareSceneHandlesClosedBaseAndRejectsMissingOrBadCrop(t *testing.T) {
	const scene = "library-sync-menu"
	base, head, out := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(out, "reviews"), 0700); err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 6, 4))
	baseRegion, headRegion := image.Rect(1, 1, 3, 4), image.Rect(2, 1, 6, 3)
	writeTestCapture(t, base, scene, img, baseRegion)
	if _, err := compareScene(base, head, out, scene); !os.IsNotExist(err) {
		t.Fatalf("missing candidate capture: %v", err)
	}
	img.SetNRGBA(5, 2, color.NRGBA{G: 50, A: 255})
	writeTestCapture(t, head, scene, img, image.Rect(0, 0, 7, 4))
	if _, err := compareScene(base, head, out, scene); err == nil {
		t.Fatal("out-of-bounds crop accepted")
	}
	writeTestCapture(t, head, scene, img, headRegion)
	closed := scene + ".closed"
	for _, dir := range []string{base, head} {
		if err := os.WriteFile(filepath.Join(dir, closed), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := compareScene(base, head, out, scene); err == nil {
		t.Fatal("candidate cannot substitute a closed menu")
	}
	if err := os.Remove(filepath.Join(head, closed)); err != nil {
		t.Fatal(err)
	}
	if kind, err := compareScene(base, head, out, scene); err != nil || kind != "closed-base" {
		t.Fatalf("closed base kind=%q err=%v", kind, err)
	}
	sheet, err := readPNG(filepath.Join(out, "reviews", scene+"-closed-base-review.png"))
	if err != nil {
		t.Fatal(err)
	}
	if sheet.Bounds().Size() != image.Pt(31, 3) || !equalPixel(sheet.At(17, 1), color.NRGBA{G: 50, A: 255}) {
		t.Fatalf("before/after regions were not joined: %v, %v", sheet.Bounds(), sheet.At(17, 1))
	}
}

func writeTestCapture(t *testing.T, dir, scene string, img image.Image, region image.Rectangle) {
	t.Helper()
	if err := writePNG(filepath.Join(dir, scene+".png"), img); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(region)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, scene+".region.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
}
