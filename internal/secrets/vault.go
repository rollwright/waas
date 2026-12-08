package secrets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Vault reads the names as keys of one secret at Path, as
// hashicorp/vault-action does: KV version 2 (its data.data) or version 1.
// It signs in with Token, or else logs in with a JWT for Role, the CI's
// OIDC token, at auth/<Mount>/login.
type Vault struct {
	// Addr is Vault's address, https://vault.example.
	Addr string
	// Path is the secret, as the API reads it: secret/data/<name> for KV 2.
	Path string
	// Token is a Vault token; "" logs in with JWT.
	Token string
	// Role is the JWT role.
	Role string
	// Mount is the JWT auth method's path; "" is jwt.
	Mount string
	// JWT gives the token to log in with: the CI's OIDC token.
	JWT func(ctx context.Context) (string, error)
	// Client makes the requests; nil is http.DefaultClient.
	Client *http.Client
}

var _ Source = Vault{}

func (v Vault) Get(ctx context.Context, names []string) (map[string]string, error) {
	if v.Addr == "" || v.Path == "" {
		return nil, errors.New("vault: the address and the secret path are needed")
	}
	token := v.Token
	if token == "" {
		var err error
		if token, err = v.login(ctx); err != nil {
			return nil, err
		}
	}
	var body struct {
		Data map[string]any `json:"data"`
	}
	if err := v.call(ctx, http.MethodGet, "v1/"+strings.TrimLeft(v.Path, "/"), token, nil, &body); err != nil {
		return nil, fmt.Errorf("vault: reading %s: %w", v.Path, err)
	}
	data := body.Data
	if inner, ok := data["data"].(map[string]any); ok {
		data = inner
	}
	out := map[string]string{}
	for _, n := range names {
		if s, ok := data[n].(string); ok {
			out[n] = s
		}
	}
	return out, nil
}

func (v Vault) login(ctx context.Context) (string, error) {
	if v.Role == "" || v.JWT == nil {
		return "", errors.New("vault: give a token, or a role to log in with the CI's OIDC token")
	}
	jwt, err := v.JWT(ctx)
	if err != nil {
		return "", fmt.Errorf("vault: %w", err)
	}
	mount := v.Mount
	if mount == "" {
		mount = "jwt"
	}
	var body struct {
		Auth struct {
			ClientToken string `json:"client_token"`
		} `json:"auth"`
	}
	in := map[string]string{"role": v.Role, "jwt": jwt}
	if err := v.call(ctx, http.MethodPost, "v1/auth/"+strings.Trim(mount, "/")+"/login", "", in, &body); err != nil {
		return "", fmt.Errorf("vault: logging in as %s: %w", v.Role, err)
	}
	if body.Auth.ClientToken == "" {
		return "", fmt.Errorf("vault: logging in as %s gave no token", v.Role)
	}
	return body.Auth.ClientToken, nil
}

// call sends in as JSON to Vault and decodes the answer into out. Vault's
// errors (its "errors" list) are the error.
func (v Vault) call(ctx context.Context, method, path, token string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(v.Addr, "/")+"/"+path, body)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("X-Vault-Token", token)
	}
	client := v.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Errors []string `json:"errors"`
		}
		_ = json.Unmarshal(raw, &e)
		if len(e.Errors) > 0 {
			return fmt.Errorf("%s: %s", resp.Status, strings.Join(e.Errors, "; "))
		}
		return errors.New(resp.Status)
	}
	return json.Unmarshal(raw, out)
}
