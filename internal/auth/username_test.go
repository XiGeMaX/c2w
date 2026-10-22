package auth

import "testing"

func TestNormalizeUsernameLengths(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		value    string
		expected string
		wantErr  bool
	}{
		{name: "minimum length", value: "ab", expected: "ab"},
		{name: "trim and lowercase", value: "  AB  ", expected: "ab"},
		{name: "below minimum", value: "a", wantErr: true},
		{name: "contains space", value: "a b", wantErr: true},
		{name: "above maximum", value: string(make([]byte, 65)), wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			actual, err := NormalizeUsername(test.value)
			if test.wantErr {
				if err == nil {
					t.Fatalf("NormalizeUsername(%q) error = nil", test.value)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeUsername(%q) error = %v", test.value, err)
			}
			if actual != test.expected {
				t.Fatalf("NormalizeUsername(%q) = %q, want %q", test.value, actual, test.expected)
			}
		})
	}
}
