// Command ui-review-diff compares the fixed native UI review scenes.
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
)

var scenes = []struct{ name, output string }{
	{"command-palette", "command_palette"},
	{"manage-library-picker", "manage_library_picker"},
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
	if err := os.MkdirAll(output, 0700); err != nil {
		return err
	}
	for _, scene := range scenes {
		name := scene.name + ".png"
		base, err := readPNG(filepath.Join(before, name))
		if err != nil {
			return err
		}
		head, err := readPNG(filepath.Join(after, name))
		if err != nil {
			return err
		}
		diff, err := comparePixels(base, head)
		if err != nil {
			return fmt.Errorf("%s: %w", scene.name, err)
		}
		if diff != nil {
			if err := writePNG(filepath.Join(output, name), diff); err != nil {
				return err
			}
		}
		fmt.Printf("%s=%t\n", scene.output, diff != nil)
	}
	return os.WriteFile(filepath.Join(output, "complete.txt"), []byte("Comparison complete.\n"), 0600)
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

func comparePixels(base, head image.Image) (*image.NRGBA, error) {
	bounds := base.Bounds()
	if bounds != head.Bounds() {
		return nil, fmt.Errorf("viewport sizes differ: %v and %v", bounds, head.Bounds())
	}
	diff := image.NewNRGBA(bounds)
	marker := color.NRGBA{R: 255, B: 180, A: 255}
	changed := false
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			a, b := base.At(x, y), head.At(x, y)
			if equalPixel(a, b) {
				gray := color.GrayModel.Convert(b).(color.Gray).Y / 2
				diff.SetNRGBA(x, y, color.NRGBA{R: gray, G: gray, B: gray, A: 255})
				continue
			}
			changed = true
			diff.SetNRGBA(x, y, marker)
		}
	}
	if !changed {
		return nil, nil
	}
	return diff, nil
}

func equalPixel(a, b color.Color) bool {
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}
