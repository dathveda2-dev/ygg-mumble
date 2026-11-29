package server

import "testing"

func TestGeneratePassword(t *testing.T) {
	p1, err := GeneratePassword(16)
	if err != nil {
		t.Fatalf("GeneratePassword failed: %v", err)
	}
	if len(p1) != 16 {
		t.Fatalf("expected length 16, got %d (%q)", len(p1), p1)
	}

	p2, err := GeneratePassword(16)
	if err != nil {
		t.Fatalf("second GeneratePassword failed: %v", err)
	}
	if p1 == p2 {
		t.Fatalf("expected two generated passwords to differ, both were %q", p1)
	}
}
