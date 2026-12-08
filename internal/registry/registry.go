// Package registry asks an image registry about images. For now it asks
// through docker buildx imagetools, with the credentials docker has.
package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

// Inspect runs a command and returns its stdout; tests replace it.
var Inspect = func(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(errOut.String()))
	}
	return out.Bytes(), nil
}

// Digest is the digest (sha256:…) of the image ref, registry/name:tag.
func Digest(ctx context.Context, ref string) (string, error) {
	out, err := Inspect(ctx, "docker", "buildx", "imagetools", "inspect", ref, "--format", "{{json .Manifest}}")
	if err != nil {
		return "", err
	}
	var m struct {
		Digest string `json:"digest"`
	}
	if err := json.Unmarshal(out, &m); err != nil || m.Digest == "" {
		return "", fmt.Errorf("no digest for %s in %q", ref, strings.TrimSpace(string(out)))
	}
	return m.Digest, nil
}
