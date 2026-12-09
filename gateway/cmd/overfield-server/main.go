// Command overfield-server publishes resource packs and hosts the launcher endpoints.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"overfield-launchers/internal/auth"
	"overfield-launchers/internal/packs"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: overfield-server <serve|doctor|keygen|publish|account-add|account-register> [flags]")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	parse := func() error {
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return errors.New("unexpected positional arguments")
		}
		return nil
	}
	switch args[0] {
	case "keygen":
		private := flags.String("private", "", "new private key file")
		public := flags.String("public", "", "new public key file")
		if err := parse(); err != nil {
			return err
		}
		if *private == "" || *public == "" {
			return errors.New("keygen requires --private and --public")
		}
		return packs.GenerateKeys(*private, *public)
	case "publish":
		source := flags.String("input", "", "directory of resources you distribute")
		target := flags.String("output", "", "server data pack directory")
		key := flags.String("private", "", "signing key file")
		channel := flags.String("channel", "cn-pc", "client channel")
		clientVersion := flags.String("client-version", "", "matching client program version")
		version := flags.Uint64("version", 0, "increasing data pack version")
		if err := parse(); err != nil {
			return err
		}
		if *source == "" || *target == "" || *key == "" || *clientVersion == "" || *version == 0 {
			return errors.New("publish requires --input, --output, --private, --client-version and a positive --version")
		}
		release := packs.Release{Channel: *channel, ClientVersion: *clientVersion, Version: *version}
		return packs.Publish(*source, *target, *key, release)
	case "account-add", "account-register":
		accounts := flags.String("accounts", "", "private accounts JSON file")
		uid := flags.Uint("uid", 0, "numeric SDK UID")
		if err := parse(); err != nil {
			return err
		}
		if *accounts == "" || *uid == 0 || uint64(*uid) > uint64(^uint32(0)) {
			return errors.New("account-add requires --accounts and a nonzero 32-bit --uid")
		}
		if args[0] == "account-register" {
			body, err := io.ReadAll(io.LimitReader(os.Stdin, 65))
			if err != nil || len(body) > 64 {
				return errors.New("invalid registration input")
			}
			return auth.RegisterAccount(*accounts, uint32(*uid), strings.TrimSpace(string(body)))
		}
		code, err := auth.CreateAccount(*accounts, uint32(*uid))
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, strings.TrimSpace(code))
		return err
	case "doctor":
		config := flags.String("config", "", "server configuration JSON file")
		publicKey := flags.String("public", "", "data pack verification key")
		hostname := flags.String("tls-hostname", "", "optional expected HTTPS hostname or IP")
		if err := parse(); err != nil {
			return err
		}
		if *config == "" || *publicKey == "" {
			return errors.New("doctor requires --config and --public")
		}
		cfg, err := readConfig(*config)
		if err != nil {
			return err
		}
		report, err := checkDeployment(cfg, *publicKey, *hostname, time.Now())
		if err != nil {
			return err
		}
		return json.NewEncoder(stdout).Encode(report)
	case "serve":
		config := flags.String("config", "", "server configuration JSON file")
		stopStdin := flags.Bool("stop-stdin", false, "stop when the supervising desktop closes standard input")
		if err := parse(); err != nil {
			return err
		}
		if *config == "" {
			return errors.New("serve requires --config")
		}
		cfg, err := readConfig(*config)
		if err != nil {
			return err
		}
		if *stopStdin {
			child, stop := context.WithCancel(ctx)
			defer stop()
			go func() {
				_, _ = bufio.NewReader(os.Stdin).ReadByte()
				stop()
			}()
			ctx = child
		}
		return serve(ctx, cfg, stderr)
	case "-h", "--help":
		fmt.Fprintln(stdout, "usage: overfield-server <serve|doctor|keygen|publish|account-add|account-register> [flags]")
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}
