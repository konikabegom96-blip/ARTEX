package server

import "testing"

func TestClampEvidencePreviewLength(t *testing.T) {
	cases := []struct {
		in   int64
		want int64
	}{
		{0, evidencePreviewDefaultLength},
		{1, 1},
		{evidencePreviewDefaultLength, evidencePreviewDefaultLength},
		{evidencePreviewMaxLength, evidencePreviewMaxLength},
		{evidencePreviewMaxLength + 1, evidencePreviewMaxLength},
		{1 << 40, evidencePreviewMaxLength},
	}
	for _, tc := range cases {
		if got := clampEvidencePreviewLength(tc.in); got != tc.want {
			t.Errorf("clampEvidencePreviewLength(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}
