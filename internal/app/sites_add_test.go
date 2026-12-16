package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/config"
)

// addFixture - a host over an empty sites root whose engine runs answer
// with install (an output starting with "ERR " fails), recording the
// commands it runs; the new site answers /healthz.
func addFixture(t *testing.T, install string) (*sitesHost, *[][]string, *[]string) {
	t.Helper()
	root := t.TempDir()
	var runs [][]string
	var commands []string
	h := &sitesHost{engine: "/opt/kosatka", root: root, out: &strings.Builder{}, pause: func(time.Duration) {}}
	h.run = func(_ context.Context, s hostSite, _ string, args ...string) (string, error) {
		runs = append(runs, append([]string{s.Name}, args...))
		if args[0] == "config" {
			return `{"port": 8101, "metrics_listen": "127.0.0.1:9101"}`, nil
		}
		if rest, failed := strings.CutPrefix(install, "ERR "); failed {
			return rest, errors.New("exit status 1")
		}
		return install, nil
	}
	h.command = func(_ context.Context, name string, args ...string) (string, error) {
		commands = append(commands, name+" "+strings.Join(args, " "))
		return "", nil
	}
	h.status = func(context.Context, string) (int, error) { return 200, nil }
	return h, &runs, &commands
}

// testNewSite - a valid new site on port.
func testNewSite(name string, port int) newSite {
	return newSite{Name: name, Port: port, URL: "https://" + name + ".example.com", DBDriver: "postgres", DBHost: "127.0.0.1",
		DBName: name, DBUser: name, DBPassword: `pa"ss\word`, Install: []string{"install", "-site-name", "Shop", "-admin-name", "admin", "-admin-email", "admin@example.com", "-language", "en"}}
}

// TestSitesAdd - the site's directory, config and secrets, its install
// through the engine, its start and the nginx site.
func TestSitesAdd(t *testing.T) {
	h, runs, commands := addFixture(t, "install: done\n")
	s := testNewSite("shop", 18732)
	if err := h.add(context.Background(), &s, defaultStart, time.Second, ""); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(h.root, "shop")
	cfg, _ := os.ReadFile(filepath.Join(dir, siteConfigFile))
	for _, want := range []string{"port: 18732", "listen_address: 127.0.0.1", "public_base_url: https://shop.example.com", "driver: postgres", "scheme: shop"} {
		if !strings.Contains(string(cfg), want) {
			t.Errorf("site.yaml lacks %q:\n%s", want, cfg)
		}
	}
	if strings.Contains(string(cfg), "metrics:") {
		t.Errorf("metrics without -metrics-port:\n%s", cfg)
	}
	envFile := filepath.Join(dir, siteEnvFile)
	if fi, err := os.Stat(envFile); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("site.env mode %v, %v; want 0600", fi.Mode().Perm(), err)
	}
	f, _ := os.Open(envFile)
	vars, err := parseEnvFile(f)
	_ = f.Close()
	got := strings.Join(vars, "\n")
	if err != nil || !strings.Contains(got, `DB_PASSWORD=pa"ss\word`) || !strings.Contains(got, "DB_USER=shop") || !strings.Contains(got, "SESSION_SECRET_KEY=") || !strings.Contains(got, "SECRETS_KEY=") {
		t.Errorf("site.env reads %q, %v", vars, err)
	}
	for _, sub := range []string{"themes", "private", "web/uploads"} {
		if fi, err := os.Stat(filepath.Join(dir, sub)); err != nil || !fi.IsDir() {
			t.Errorf("no %s: %v", sub, err)
		}
	}
	if want := []string{"shop", "install", "-site-name", "Shop", "-admin-name", "admin", "-admin-email", "admin@example.com", "-language", "en"}; !reflect.DeepEqual((*runs)[0], want) {
		t.Errorf("ran %q, want %q", (*runs)[0], want)
	}
	if want := []string{"systemctl enable --now kosatka-site@shop"}; !reflect.DeepEqual(*commands, want) {
		t.Errorf("commands %q, want %q", *commands, want)
	}
	out := h.out.(*strings.Builder).String()
	for _, want := range []string{"server_name shop.example.com;", "proxy_pass http://127.0.0.1:18732;", "root " + filepath.Join(dir, "web") + ";", "healthy: http://127.0.0.1:18732/healthz"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
}

// TestSitesAddChecks - what add refuses before writing anything.
func TestSitesAddChecks(t *testing.T) {
	h, _, _ := addFixture(t, "")
	if err := os.MkdirAll(filepath.Join(h.root, "blog"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.root, "blog", siteConfigFile), []byte("port: 8101\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, mod := range map[string]func(*newSite){
		"a bad name":                     func(s *newSite) { s.Name = "Shop!" },
		"a taken name":                   func(s *newSite) { s.Name = "blog" },
		"no address":                     func(s *newSite) { s.URL = "shop.example.com" },
		"another database":               func(s *newSite) { s.DBDriver = "sqlite" },
		"no database":                    func(s *newSite) { s.DBName = "" },
		"no password":                    func(s *newSite) { s.DBPassword = "" },
		"a port out of range":            func(s *newSite) { s.Port = 70000 },
		"another site's port":            func(s *newSite) { s.Port = 8101 },
		"metrics on its port":            func(s *newSite) { s.MetricsPort = s.Port },
		"another site's metrics port":    func(s *newSite) { s.MetricsPort = 9101 },
		"metrics on another site's port": func(s *newSite) { s.MetricsPort = 8101 },
		"a metrics port out of range":    func(s *newSite) { s.MetricsPort = 70000 },
	} {
		s := testNewSite("shop", 18733)
		mod(&s)
		if err := h.add(context.Background(), &s, "", time.Second, ""); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := os.Stat(filepath.Join(h.root, "shop")); err == nil {
		t.Error("a refused site left its directory")
	}
}

// TestSitesAddInstallFails - a failed install removes the directory and
// starts nothing.
func TestSitesAddInstallFails(t *testing.T) {
	h, _, commands := addFixture(t, "ERR install: the database has the core already\n")
	s := testNewSite("shop", 18734)
	err := h.add(context.Background(), &s, defaultStart, time.Second, "")
	if err == nil || !strings.Contains(err.Error(), "installing it") {
		t.Fatalf("error %v", err)
	}
	if _, err := os.Stat(filepath.Join(h.root, "shop")); err == nil {
		t.Error("the directory stays after a failed install")
	}
	if len(*commands) != 0 {
		t.Errorf("started %q after a failed install", *commands)
	}
}

// TestNginxSiteUploads - the nginx site serves the uploads as the
// application does: images sandboxed, PDF shown without a sandbox (the
// browser's viewer), anything else downloaded and sandboxed.
func TestNginxSiteUploads(t *testing.T) {
	out := nginxSite("/opt/kosatka/engine", "/opt/kosatka/sites/shop", testNewSite("shop", 18733))
	block := func(start string) string {
		t.Helper()
		i := strings.Index(out, start)
		if i < 0 {
			t.Fatalf("no %q in:\n%s", start, out)
		}
		return out[i : i+strings.Index(out[i:], "}")]
	}
	if images := block(`location ~* \.(jpe?g|png|gif|webp)$ {`); !strings.Contains(images, "sandbox") || !strings.Contains(images, "nosniff") {
		t.Errorf("images without the sandbox:\n%s", images)
	}
	if pdf := block(`location ~* \.pdf$ {`); strings.Contains(pdf, "sandbox") || !strings.Contains(pdf, "nosniff") {
		t.Errorf("PDF sandboxed, or without nosniff:\n%s", pdf)
	}
	if !strings.Contains(out, `add_header Content-Disposition "attachment" always;`) {
		t.Error("other files not downloaded")
	}
}

// TestSitesAddMetricsPort - -metrics-port writes metrics.listen on the
// loopback address.
func TestSitesAddMetricsPort(t *testing.T) {
	h, _, _ := addFixture(t, "install: done\n")
	s := testNewSite("shop", 18735)
	s.MetricsPort = 18736
	if err := h.add(context.Background(), &s, "", time.Second, ""); err != nil {
		t.Fatal(err)
	}
	cfg, _ := os.ReadFile(filepath.Join(h.root, "shop", siteConfigFile))
	if !strings.Contains(string(cfg), "metrics:\n  listen: 127.0.0.1:18736\n") {
		t.Errorf("site.yaml lacks metrics.listen:\n%s", cfg)
	}
}

func TestListenPort(t *testing.T) {
	for addr, want := range map[string]int{"127.0.0.1:9101": 9101, ":9102": 9102, "": 0, "localhost": 0, "[::1]:9103": 9103} {
		if got := listenPort(addr); got != want {
			t.Errorf("listenPort(%q) = %d, want %d", addr, got, want)
		}
	}
}

// TestSitesAddWebInstaller - without app install's flags the site isn't
// installed but started: its installation code in site.env, the
// installer's link printed.
func TestSitesAddWebInstaller(t *testing.T) {
	h, runs, commands := addFixture(t, "install: done\n")
	s := testNewSite("shop", 18737)
	s.Install = nil
	if err := h.add(context.Background(), &s, defaultStart, time.Second, ""); err != nil {
		t.Fatal(err)
	}
	for _, run := range *runs {
		if run[1] == "install" {
			t.Errorf("ran %q", run)
		}
	}
	if want := []string{"systemctl enable --now kosatka-site@shop"}; !reflect.DeepEqual(*commands, want) {
		t.Errorf("commands %q, want %q", *commands, want)
	}
	f, _ := os.Open(filepath.Join(h.root, "shop", siteEnvFile))
	vars, err := parseEnvFile(f)
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	code := ""
	for _, v := range vars {
		if c, ok := strings.CutPrefix(v, "INSTALL_CODE="); ok {
			code = c
		}
	}
	if len(code) != installCodeLength || strings.Trim(code, installCodeAlphabet) != "" {
		t.Fatalf("INSTALL_CODE %q in %q", code, vars)
	}
	out := h.out.(*strings.Builder).String()
	if want := "https://shop.example.com/install?code=" + displayCode(code); !strings.Contains(out, want) {
		t.Errorf("output lacks %q:\n%s", want, out)
	}
	if s.InstallCode != code {
		t.Errorf("the site's code %q, site.env's %q", s.InstallCode, code)
	}
}

// TestSitesAddFreePort - without -port a site takes the first port from
// the default one that no other site has and nothing listens on.
func TestSitesAddFreePort(t *testing.T) {
	h, _, _ := addFixture(t, "install: done\n")
	if err := os.MkdirAll(filepath.Join(h.root, "blog"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.root, "blog", siteConfigFile), []byte("port: 3333\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := h.run
	h.run = func(ctx context.Context, s hostSite, engine string, args ...string) (string, error) {
		if args[0] == "config" {
			return fmt.Sprintf(`{"port": %d}`, config.DefaultPort), nil
		}
		return run(ctx, s, engine, args...)
	}
	// Something listens on the first port after the other site's (or did
	// already).
	if busy, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", config.DefaultPort+1)); err == nil {
		defer func() { _ = busy.Close() }()
	}
	want := config.DefaultPort + 2
	for !portFree(want) {
		want++
	}
	s := testNewSite("shop", 0)
	if err := h.add(context.Background(), &s, "", time.Second, ""); err != nil {
		t.Fatal(err)
	}
	if s.Port != want {
		t.Errorf("port %d, want %d", s.Port, want)
	}
	cfg, _ := os.ReadFile(filepath.Join(h.root, "shop", siteConfigFile))
	if !strings.Contains(string(cfg), fmt.Sprintf("port: %d\n", want)) {
		t.Errorf("site.yaml lacks the port %d:\n%s", want, cfg)
	}
}

// TestSitesAddInstallFlags - app install's flags go together, and the
// ones of its content only with them.
func TestSitesAddInstallFlags(t *testing.T) {
	for name, args := range map[string][]string{
		"a site name alone":            {"-site-name", "Shop"},
		"no administrator's e-mail":    {"-site-name", "Shop", "-admin-name", "admin"},
		"demo for the web installer":   {"-demo"},
		"a language for the installer": {"-language", "de"},
		"modules for the installer":    {"-modules", "all"},
	} {
		h, _, _ := addFixture(t, "")
		args := append([]string{"shop", "-url", "https://shop.example.com", "-db-name", "shop", "-start", ""}, args...)
		if code := h.runSitesAdd(args); code != 2 {
			t.Errorf("%s: exit %d, want 2", name, code)
		}
	}
}

// TestNginxSiteHTTP - a site on an http:// address is served over plain
// HTTP: no certificate, no redirect.
func TestNginxSiteHTTP(t *testing.T) {
	s := testNewSite("shop", 18738)
	s.URL = "http://shop.lan"
	out := nginxSite("/opt/kosatka/engine", "/opt/kosatka/sites/shop", s)
	for _, unwanted := range []string{"443", "ssl", "letsencrypt", "return 301"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("an http site with %q:\n%s", unwanted, out)
		}
	}
	for _, want := range []string{"listen 80;", "server_name shop.lan;", "proxy_pass http://127.0.0.1:18738;", "location ^~ /static/ {"} {
		if !strings.Contains(out, want) {
			t.Errorf("an http site lacks %q:\n%s", want, out)
		}
	}
	if got := strings.Count(out, "server {"); got != 1 {
		t.Errorf("%d server blocks, want 1", got)
	}
}

// TestSitesNginx - app sites nginx prints a site's server blocks from
// its config.
func TestSitesNginx(t *testing.T) {
	h, _, _ := addFixture(t, "")
	dir := filepath.Join(h.root, "blog")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, siteConfigFile), []byte("port: 8101\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.run = func(_ context.Context, _ hostSite, _ string, args ...string) (string, error) {
		return `{"port": 8101, "public_base_url": "https://blog.example.com"}`, nil
	}
	if err := h.nginx(context.Background(), "blog"); err != nil {
		t.Fatal(err)
	}
	out := h.out.(*strings.Builder).String()
	for _, want := range []string{"# The site blog of Kosatka", "server_name blog.example.com;", "listen 443 ssl;", "proxy_pass http://127.0.0.1:8101;", "root " + filepath.Join(dir, "web") + ";"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if err := h.nginx(context.Background(), "shop"); err == nil {
		t.Error("no error for a site that isn't there")
	}
}
