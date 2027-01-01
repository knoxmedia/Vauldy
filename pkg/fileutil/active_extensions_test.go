package fileutil

import "testing"

func TestActiveExtensionListsSortedSnapshot(t *testing.T) {
	t.Cleanup(ResetForTest)
	custom := []string{".ts", ".mp4"}
	if err := Configure(ExtensionConfig{Video: &custom}); err != nil {
		t.Fatal(err)
	}
	got := ActiveExtensionLists()
	if len(got.Video) != 2 || got.Video[0] != ".mp4" || got.Video[1] != ".ts" {
		t.Fatalf("video=%v want [.mp4 .ts]", got.Video)
	}
	if len(got.Audio) == 0 || len(got.Image) == 0 || len(got.Document) == 0 {
		t.Fatalf("other categories must keep defaults: %+v", got)
	}
	// Mutating the snapshot must not affect a later call.
	got.Video[0] = ".mutated"
	again := ActiveExtensionLists()
	if again.Video[0] != ".mp4" {
		t.Fatalf("snapshot must be a copy, got %v", again.Video)
	}
}
