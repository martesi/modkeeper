package logic

import "testing"

func TestParsePathInputTrimsDeduplicatesAndValidatesArchives(t *testing.T) {
	got := ParsePathInput(" /mods/a.zip, /mods/a.zip\n/mods/readme.txt ", PathInputArchives)
	if len(got.Values) != 1 || got.Values[0] != "/mods/a.zip" || len(got.Rejected) != 1 {
		t.Fatalf("parsed paths = %#v", got)
	}
}

func TestSupportedArchiveExtensionsAndPickerFailureDisplay(t *testing.T) {
	if ext, ok := SupportedArchiveExtension("C:\\mods\\mod.7Z"); !ok || ext != "7z" {
		t.Fatalf("extension = %q, %v", ext, ok)
	}
	if got := PickerRejectionMessage("Could not start import.", true); got != "Could not start import." {
		t.Fatalf("message = %q", got)
	}
	if got := PickerRejectionMessage("unused", false); got != "" {
		t.Fatalf("success message = %q", got)
	}
}

func TestSupportedArchivePathEdgeCases(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{{"mod.release.backup.zip", true}, {"mod.zip.backup", false}, {".zip", false}, {"/mods/", false}, {"C:\\mods\\", false}, {"mod.ZIP", true}}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			if got := IsSupportedArchivePath(tc.path); got != tc.want {
				t.Fatalf("supported = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseSinglePathKeepsOnlyFirstTrimmedUniqueValue(t *testing.T) {
	got := ParsePathInput("  C:\\SPT\\  \n /another/path ", PathInputSingle)
	if len(got.Values) != 1 || got.Values[0] != "C:\\SPT\\" || len(got.Rejected) != 0 {
		t.Fatalf("single path = %#v", got)
	}
}
