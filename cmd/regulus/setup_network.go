package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/netsetup"
)

func runSetupNetwork(args []string) int {
	return runSetupNetworkIO(args, os.Stdin, os.Stdout, os.Stderr)
}

func runSetupNetworkIO(args []string, in io.Reader, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("setup-network", flag.ContinueOnError)
	fs.SetOutput(errOut)
	mode := fs.String("mode", "", "network mode: loopback, https, or proxy")
	listen := fs.String("listen", "", "listen address (host:port)")
	publicURL := fs.String("public-url", "", "public HTTPS URL (enables Passkeys)")
	tlsCert := fs.String("tls-cert", "", "path to TLS certificate PEM")
	tlsKey := fs.String("tls-key", "", "path to TLS private key PEM")
	selfSigned := fs.Bool("self-signed", false, "generate a local self-signed TLS certificate (https mode)")
	proxies := fs.String("trusted-proxies", "", "comma-separated reverse proxy IPs or CIDRs (proxy mode)")
	cfgPath := fs.String("config", config.DefaultFile, "path to config.yaml")
	dryRun := fs.Bool("dry-run", false, "validate only without writing config.yaml")
	jsonOut := fs.Bool("json", false, "output machine-readable JSON")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	cfg, err := config.Load([]string{"--config", *cfgPath}, os.Getenv, io.Discard)
	if err != nil {
		cfg = config.Default()
		err = nil
	}

	req := netsetup.Request{
		Mode:       *mode,
		Listen:     *listen,
		PublicURL:  *publicURL,
		TLSCert:    *tlsCert,
		TLSKey:     *tlsKey,
		SelfSigned: *selfSigned,
	}
	if *proxies != "" {
		for _, p := range strings.Split(*proxies, ",") {
			if p = strings.TrimSpace(p); p != "" {
				req.TrustedProxies = append(req.TrustedProxies, p)
			}
		}
	}

	if req.Mode == "" {
		req = promptNetworkSetup(in, out, cfg)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	opts := netsetup.Options{DataDir: cfg.DataDir}
	var res netsetup.ValidationResult
	if *dryRun {
		res = netsetup.Validate(ctx, req, opts)
	} else {
		res, err = netsetup.Apply(ctx, *cfgPath, req, opts)
	}

	if *jsonOut {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
	} else {
		for _, c := range res.Checks {
			_, _ = fmt.Fprintf(out, "  [%-4s] %-16s %s\n", strings.ToUpper(c.Status), c.ID, c.Summary)
			if c.Detail != "" {
				_, _ = fmt.Fprintf(out, "         %s\n", c.Detail)
			}
		}
		if err == nil && !*dryRun && res.Valid {
			_, _ = fmt.Fprintf(out, "Saved network configuration to %s. Restart regulus to apply changes.\n", *cfgPath)
		}
	}
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "regulus setup-network: %v\n", err)
		return 1
	}
	if !res.Valid {
		return 1
	}
	return 0
}

func promptNetworkSetup(in io.Reader, out io.Writer, cfg config.Config) netsetup.Request {
	r := bufio.NewReader(in)
	ask := func(prompt, def string) string {
		if def != "" {
			_, _ = fmt.Fprintf(out, "%s [%s]: ", prompt, def)
		} else {
			_, _ = fmt.Fprintf(out, "%s: ", prompt)
		}
		line, _ := r.ReadString('\n')
		line = strings.TrimSpace(line)
		if line == "" {
			return def
		}
		return line
	}
	_, _ = fmt.Fprintln(out, "Regulus Network Setup:")
	_, _ = fmt.Fprintln(out, "  1) loopback - local machine only (127.0.0.1:8080, no Passkeys)")
	_, _ = fmt.Fprintln(out, "  2) https    - direct HTTPS (LAN/remote access, Passkeys, Terminal)")
	_, _ = fmt.Fprintln(out, "  3) proxy    - behind a TLS reverse proxy (trusted_proxies + public_url)")
	choice := ask("Choose mode (loopback/https/proxy)", "loopback")
	switch choice {
	case "2", "https":
		req := netsetup.Request{
			Mode:      netsetup.ModeHTTPS,
			Listen:    ask("Listen address", "0.0.0.0:8443"),
			PublicURL: ask("Public HTTPS URL (e.g. https://hub.example.com)", cfg.PublicURL),
		}
		ss := strings.ToLower(ask("Generate local self-signed certificate? (y/N)", "n"))
		if ss == "y" || ss == "yes" {
			req.SelfSigned = true
		} else {
			req.TLSCert = ask("TLS certificate PEM path", cfg.TLSCert)
			req.TLSKey = ask("TLS private key PEM path", cfg.TLSKey)
		}
		return req
	case "3", "proxy":
		rawProxies := ask("Trusted proxy IPs/CIDRs (comma-separated)", "127.0.0.1,::1")
		var list []string
		for _, p := range strings.Split(rawProxies, ",") {
			if p = strings.TrimSpace(p); p != "" {
				list = append(list, p)
			}
		}
		return netsetup.Request{
			Mode:           netsetup.ModeProxy,
			Listen:         ask("Listen address", "127.0.0.1:8080"),
			TrustedProxies: list,
			PublicURL:      ask("Public HTTPS URL (e.g. https://hub.example.com)", cfg.PublicURL),
		}
	default:
		return netsetup.Request{
			Mode:   netsetup.ModeLoopback,
			Listen: ask("Listen address", "127.0.0.1:8080"),
		}
	}
}
