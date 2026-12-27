package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

type Config struct {
	Addr    string `toml:"addr"`
	BaseURL string `toml:"base_url"`
	Mode    string `toml:"mode"`
}

func Default() Config { return Config{"127.0.0.1:8081", "http://127.0.0.1:8081", "preview"} }
func (c Config) Validate() error {
	host, port, err := net.SplitHostPort(c.Addr)
	n, portErr := strconv.Atoi(port)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() || portErr != nil || n < 1 || n > 65535 {
		return fmt.Errorf("addr must be a loopback IP and port")
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return fmt.Errorf("base_url must be an origin without credentials or a path")
	}
	switch c.Mode {
	case "preview":
		if u.Scheme != "http" || u.Host != c.Addr {
			return fmt.Errorf("preview base_url must match the loopback HTTP address")
		}
	case "production":
		if u.Scheme != "https" || u.Host != strings.ToLower(u.Host) || len(u.Host) > 253 || !domainName.MatchString(u.Host) {
			return fmt.Errorf("production base_url must be an HTTPS DNS name without a port")
		}
	default:
		return fmt.Errorf("unknown mode %q", c.Mode)
	}
	return nil
}

var domainName = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func (c Config) PublicHost() string {
	u, err := url.Parse(c.BaseURL)
	if err != nil {
		return ""
	}
	return u.Host
}
func Load(dir string) (Config, error) {
	var c Config
	b, err := os.ReadFile(filepath.Join(dir, "config.toml"))
	if err != nil {
		return c, err
	}
	if err = toml.Unmarshal(b, &c); err != nil {
		return c, err
	}
	return c, c.Validate()
}
func Write(dir string, c Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	b, err := toml.Marshal(c)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "config.toml"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	ce := f.Close()
	if err != nil {
		return err
	}
	return ce
}
