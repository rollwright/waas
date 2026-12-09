package main

import (
	"bytes"
	"flag"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rollwright/waas/internal/ui/app"
)

func TestParse(t *testing.T) {
	var out bytes.Buffer
	getenv := func(k string) string {
		return map[string]string{"WAAS_UI_DATABASE_URL": "postgres://db", "WAAS_UI_SERVE_PORT": "9",
			"WAAS_UI_LOGIN_CONFIG": "/login.yaml", "WAAS_UI_SESSION_KEY": "sk"}[k]
	}
	c, err := parse([]string{"--keys-dir", "/k"}, getenv, &out)
	require.NoError(t, err)
	assert.Equal(t, app.Config{Port: "9", DatabaseURL: "postgres://db", KeysDir: "/k",
		LoginConfig: "/login.yaml", SessionKey: "sk", Version: "dev"}, c)

	c, err = parse([]string{"-p", "7000"}, func(string) string { return "" }, &out)
	require.NoError(t, err)
	assert.Equal(t, "7000", c.Port)
	c, err = parse(nil, func(string) string { return "" }, &out)
	require.NoError(t, err)
	assert.Empty(t, c.Port, "app.Address defaults it")

	_, err = parse([]string{"--version"}, getenv, &out)
	assert.ErrorIs(t, err, flag.ErrHelp)
	assert.Equal(t, "waas-ui dev\n", out.String())

	_, err = parse([]string{"--nope"}, getenv, &out)
	assert.Error(t, err)
}
