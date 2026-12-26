package api

import (
	"errors"
	"testing"

	"github.com/StackEye-IO/stackeye-go-sdk/config"
)

func TestGetCredentials_Environment(t *testing.T) {
	saved := func() *config.Config {
		cfg := config.NewConfig()
		cfg.CurrentContext = "work"
		cfg.SetContext("work", &config.Context{APIURL: "https://saved.example.com", APIKey: "se_saved"})
		return cfg
	}
	for name, tt := range map[string]struct {
		cfg      *config.Config
		key, url string
		want     Credentials
		wantErr  error
	}{
		"key without any context": {config.NewConfig(), "se_env", "", Credentials{EnvironmentKeyLabel, "se_env", config.DefaultAPIURL}, nil},
		"key and URL":             {config.NewConfig(), "se_env", "https://env.example.com", Credentials{EnvironmentKeyLabel, "se_env", "https://env.example.com"}, nil},
		"key wins over context":   {saved(), "se_env", "", Credentials{EnvironmentKeyLabel, "se_env", "https://saved.example.com"}, nil},
		"URL wins over context":   {saved(), "", "https://env.example.com", Credentials{"work", "se_saved", "https://env.example.com"}, nil},
		"context only":            {saved(), "", "", Credentials{"work", "se_saved", "https://saved.example.com"}, nil},
		"URL without a key":       {config.NewConfig(), "", "https://env.example.com", Credentials{}, ErrNoCurrentContext},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("STACKEYE_API_KEY", tt.key)
			t.Setenv("STACKEYE_API_URL", tt.url)
			previous := SetConfigGetter(func() *config.Config { return tt.cfg })
			t.Cleanup(func() { SetConfigGetter(previous) })

			got, err := GetCredentials()
			if !errors.Is(err, tt.wantErr) || got != tt.want {
				t.Fatalf("GetCredentials() = %+v, %v; want %+v, %v", got, err, tt.want, tt.wantErr)
			}
			if tt.wantErr != nil {
				return
			}
			if c, err := GetClient(); err != nil || c.BaseURL() != tt.want.APIURL {
				t.Fatalf("GetClient() uses %v, %v; want %s", c, err, tt.want.APIURL)
			}
		})
	}
}
