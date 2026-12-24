// Command ui-review-diff compares the fixed native UI review scenes.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
)

var scenes = []string{
	"library", "library-empty", "library-sync-menu", "library-add-menu",
	"manage-library-footer", "manage-library-remove", "manage-library-picker",
}

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: ui-review-diff BEFORE_DIR AFTER_DIR DIFF_DIR")
		os.Exit(2)
	}
	if err := compareScenes(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func compareScenes(before, after, output string) error {
	if err := os.MkdirAll(filepath.Join(output, "reviews"), 0700); err != nil {
		return err
	}
	changed := false
	for _, scene := range scenes {
		kind, err := compareScene(before, after, output, scene)
		if err != nil {
			return fmt.Errorf("%s: %w", scene, err)
		}
		if kind != "" {
			changed = true
			fmt.Printf("%s=%s\n", strings.ReplaceAll(scene, "-", "_"), kind)
		}
	}
	fmt.Printf("changed=%t\n", changed)
	return os.WriteFile(filepath.Join(output, "complete.txt"), []byte("Comparison complete.\n"), 0600)
}

func compareScene(before, after, output, name string) (string, error) {
	base, baseRegion, err := readScene(before, name)
	if err != nil {
		return "", err
	}
	head, headRegion, err := readScene(after, name)
	if err != nil {
		return "", err
	}
	suffix := ""
	for _, dir := range []string{before, after} {
		if _, err := os.Stat(filepath.Join(dir, name+".closed")); err == nil {
			if dir != before || name != "library-sync-menu" {
				return "", errors.New("only base Sync may lack its menu")
			}
			suffix = "-closed-base"
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	region := baseRegion.Union(headRegion)
	diff, changes, focusedChange, err := comparePixels(base, head, region)
	if err != nil {
		return "", err
	}
	// Other scenes focus on their controls or dialog. The idle Library
	// comparison already picks up changes behind modal dialogs.
	if diff == nil || (name != "library" && !focusedChange) {
		if suffix != "" {
			return "", errors.New("expected open Sync menu to differ from closed base")
		}
		return "", nil
	}

	frames := filepath.Join(output, "frames", name+suffix)
	if err := os.MkdirAll(frames, 0700); err != nil {
		return "", err
	}
	for i, img := range []image.Image{base, head, diff} {
		if err := writePNG(filepath.Join(frames, [3]string{"before.png", "after.png", "diff.png"}[i]), img); err != nil {
			return "", err
		}
	}
	if !focusedChange {
		region = changes.Inset(-14).Intersect(base.Bounds())
	}
	review := contactSheet(region, base, head, diff)
	if err := writePNG(filepath.Join(output, "reviews", name+suffix+"-review.png"), review); err != nil {
		return "", err
	}
	if suffix != "" {
		return "closed-base", nil
	}
	return "true", nil
}

func readScene(dir, name string) (image.Image, image.Rectangle, error) {
	img, err := readPNG(filepath.Join(dir, name+".png"))
	if err != nil {
		return nil, image.Rectangle{}, err
	}
	meta := filepath.Join(dir, name+".region.json")
	raw, err := os.ReadFile(meta)
	if err != nil {
		return nil, image.Rectangle{}, err
	}
	var region image.Rectangle
	if err := json.Unmarshal(raw, &region); err != nil {
		return nil, region, fmt.Errorf("decode %s: %w", meta, err)
	}
	if region.Empty() || !region.In(img.Bounds()) {
		return nil, region, fmt.Errorf("crop %v outside viewport %v", region, img.Bounds())
	}
	return img, region, nil
}

// Align all panels to the same screen coordinates. Stack wide groups (such as
// the Manage footer) so their labels stay readable when the image fits a PR.
func contactSheet(region image.Rectangle, frames ...image.Image) image.Image {
	const gap = 8
	size := region.Size()
	step := image.Pt(size.X+gap, 0)
	if size.X > 380 {
		step = image.Pt(0, size.Y+gap)
	}
	sheet := image.NewNRGBA(image.Rectangle{Max: size.Add(step.Mul(len(frames) - 1))})
	draw.Draw(sheet, sheet.Bounds(), &image.Uniform{color.NRGBA{R: 92, G: 99, B: 108, A: 255}}, image.Point{}, draw.Src)
	for i, frame := range frames {
		dst := image.Rectangle{Max: size}.Add(step.Mul(i))
		draw.Draw(sheet, dst, frame, region.Min, draw.Src)
	}
	return sheet
}

func readPNG(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	return img, nil
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	encodeErr := png.Encode(f, img)
	closeErr := f.Close()
	if encodeErr != nil {
		return encodeErr
	}
	return closeErr
}

func comparePixels(base, head image.Image, region image.Rectangle) (*image.NRGBA, image.Rectangle, bool, error) {
	bounds := base.Bounds()
	if bounds != head.Bounds() {
		return nil, image.Rectangle{}, false, fmt.Errorf("viewport sizes differ: %v and %v", bounds, head.Bounds())
	}
	diff := image.NewNRGBA(bounds)
	marker := color.NRGBA{R: 255, B: 180, A: 255}
	var changes image.Rectangle
	focusedChange := false
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			a, b := base.At(x, y), head.At(x, y)
			if equalPixel(a, b) {
				gray := color.GrayModel.Convert(b).(color.Gray).Y / 2
				diff.SetNRGBA(x, y, color.NRGBA{R: gray, G: gray, B: gray, A: 255})
				continue
			}
			changes = changes.Union(image.Rect(x, y, x+1, y+1))
			focusedChange = focusedChange || image.Pt(x, y).In(region)
			diff.SetNRGBA(x, y, marker)
		}
	}
	if changes.Empty() {
		diff = nil
	}
	return diff, changes, focusedChange, nil
}

func equalPixel(a, b color.Color) bool {
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}
