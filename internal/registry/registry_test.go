package registry

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestDigest(t *testing.T) {
	defer func(prev func(context.Context, ...string) ([]byte, error)) { Inspect = prev }(Inspect)
	var asked []string
	Inspect = func(_ context.Context, args ...string) ([]byte, error) {
		asked = args
		return []byte(`{"mediaType":"x","digest":"sha256:abc","size":1}`), nil
	}
	if d, err := Digest(context.Background(), "reg/api:1"); err != nil || d != "sha256:abc" {
		t.Errorf("%q, %v", d, err)
	}
	if strings.Join(asked, " ") != "docker buildx imagetools inspect reg/api:1 --format {{json .Manifest}}" {
		t.Errorf("asked %v", asked)
	}
	Inspect = func(context.Context, ...string) ([]byte, error) { return []byte(`{}`), nil }
	if _, err := Digest(context.Background(), "reg/api:1"); err == nil {
		t.Error("no digest: no error")
	}
	Inspect = func(context.Context, ...string) ([]byte, error) { return nil, errors.New("denied") }
	if _, err := Digest(context.Background(), "reg/api:1"); err == nil {
		t.Error("failed: no error")
	}
}
