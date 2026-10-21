package auth

import "testing"

func TestHashPasswordAndVerifyPassword(t *testing.T) {
	t.Parallel()

	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	if hash == "" {
		t.Fatal("HashPassword() returned an empty hash")
	}

	tests := []struct {
		name       string
		password   string
		expectedOK bool
	}{
		{name: "matching password", password: "correct horse battery staple", expectedOK: true},
		{name: "wrong password", password: "incorrect", expectedOK: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			valid, verifyErr := VerifyPassword(test.password, hash)
			if verifyErr != nil {
				t.Fatalf("VerifyPassword() error = %v", verifyErr)
			}
			if valid != test.expectedOK {
				t.Fatalf("VerifyPassword() = %v, want %v", valid, test.expectedOK)
			}
		})
	}
}

func TestGenerateAccessCode(t *testing.T) {
	t.Parallel()

	first, err := GenerateAccessCode()
	if err != nil {
		t.Fatalf("GenerateAccessCode() error = %v", err)
	}
	second, err := GenerateAccessCode()
	if err != nil {
		t.Fatalf("GenerateAccessCode() error = %v", err)
	}

	if len(first) != 8 || len(second) != 8 {
		t.Fatalf("access code lengths = %d and %d, want 8", len(first), len(second))
	}
	if first == second {
		t.Fatal("two generated access codes unexpectedly matched")
	}
}
