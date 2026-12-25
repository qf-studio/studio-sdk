package github

import (
	"reflect"
	"testing"
)

func TestExtractDirectoriesFromText(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{"one dot", "internal/a/x.go", []string{"internal/a"}},
		{"test file with two dots", "web/src/chart/Axis.test.tsx", []string{"web/src/chart"}},
		{"spec file with two dots", "server/src/mail/send.spec.ts", []string{"server/src/mail"}},
		{"css module with two dots", "web/src/chart/Axis.module.css", []string{"web/src/chart"}},
		{"three dots", "web/src/chart/Axis.a11y.test.tsx", []string{"web/src/chart"}},
		{"path at the end of a sentence", "Edit internal/a/x.go. Then internal/b/y.go", []string{"internal/a", "internal/b"}},
		{"two dots in a row end a name", "web/src/chart/Axis..tsx", nil},
		{"bare file name", "Axis.test.tsx", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := make(map[string]bool)
			for _, d := range tt.want {
				want[d] = true
			}
			if got := extractDirectoriesFromText(tt.text); !reflect.DeepEqual(got, want) {
				t.Errorf("extractDirectoriesFromText(%q) = %v, want %v", tt.text, got, want)
			}
		})
	}
}
