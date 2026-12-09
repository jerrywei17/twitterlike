package password

import "testing"

func TestHashVerify(t *testing.T) {
	h, err := Hash("correct horse", Default)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := Verify("correct horse", h); err != nil || !ok {
		t.Fatalf("Verify(correct) = %v, %v", ok, err)
	}
	if ok, err := Verify("wrong horse", h); err != nil || ok {
		t.Fatalf("Verify(wrong) = %v, %v", ok, err)
	}
	h2, _ := Hash("correct horse", Default)
	if h == h2 {
		t.Fatal("same password produced identical hashes; salt not random")
	}
}

func TestMalformed(t *testing.T) {
	for _, h := range []string{"", "plain", "$argon2i$v=19$m=1,t=1,p=1$c2FsdA$a2V5", "$argon2id$v=19$m=x$c2FsdA$a2V5", "$argon2id$v=19$m=1,t=1,p=1$!!$a2V5"} {
		if _, err := Verify("x", h); err != ErrMalformedHash {
			t.Errorf("Verify(%q) err = %v, want ErrMalformedHash", h, err)
		}
	}
}

func TestNeedsRehash(t *testing.T) {
	h, _ := Hash("pw", Default)
	if NeedsRehash(h, Default) {
		t.Error("NeedsRehash with same params = true")
	}
	stronger := Default
	stronger.Time++
	if !NeedsRehash(h, stronger) {
		t.Error("NeedsRehash with stronger params = false")
	}
}
