package scanner

import "testing"

func TestPreserveExistingMediaTitle(t *testing.T) {
	hexStem := "cc1a87794d0d4f738494672daf4b32ed"
	cases := []struct {
		existing, candidate string
		want                bool
	}{
		{"黄昏", hexStem, true},
		{"黄昏", "黄昏", false},
		{"", hexStem, false},
		{"黄昏", "新标题", false},
		{"Real Title", "not-hex-32-chars-but-long-enough", false},
		{"Keep Me", "0123456789abcdef0123456789ABCDEF", true},
	}
	for _, tc := range cases {
		if got := preserveExistingMediaTitle(tc.existing, tc.candidate); got != tc.want {
			t.Fatalf("preserve(%q,%q)=%v want %v", tc.existing, tc.candidate, got, tc.want)
		}
	}
}