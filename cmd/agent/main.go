// Command agent sends a patient's CareLink doses to the overlay from the
// patient's own computer. The patient installs it as glucose-agent.
//
//	glucose-agent connect SERVER    save the overlay's address; the key comes from stdin
//	glucose-agent signin FILE       take the CareLink sign-in from logindata.json
//	glucose-agent run [-days N]     send the last N days of doses
//	glucose-agent schedule          run every four hours on this Mac
//	glucose-agent unschedule        stop the scheduled runs
//
// The CareLink sign-in stays on this computer. Only the
// report and the notes on doses go to the overlay.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"

	"afterdose/internal/config"
)

// timeout bounds one run, so a stuck report never blocks the next run.
const timeout = 15 * time.Minute

// settings point the agent at CareLink. Tests point it at a fake.
type settings struct {
	Dir          string `env:"AGENT_DIR"`
	DirectoryURL string `env:"AGENT_DIRECTORY_URL" envDefault:"https://clcloud.minimed.eu/connect/carepartner/v13/discover/android/3.6"`
	ReportsURL   string `env:"AGENT_REPORTS_URL" envDefault:"https://commoncore.medtronic.com/reports-broker/v1"`
}

func main() {
	if err := start(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func start(args []string) error {
	cfg, err := env.ParseAs[settings]()
	if err != nil {
		return err
	}
	if cfg.Dir == "" {
		if cfg.Dir, err = defaultDir(); err != nil {
			return err
		}
	}
	commands := map[string]func(cfg settings, args []string) error{
		"connect":    connect,
		"signin":     signIn,
		"run":        run,
		"schedule":   schedule,
		"unschedule": unschedule,
	}
	name, params := "", []string{}
	if len(args) > 0 {
		name, params = args[0], args[1:]
	}
	command, ok := commands[name]
	if !ok {
		return errors.New("usage: glucose-agent connect SERVER | signin FILE | run [-days N] | schedule | unschedule")
	}
	return command(cfg, params)
}

// connect saves where doses go and the key that lets them in.
func connect(cfg settings, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: glucose-agent connect SERVER")
	}
	server, err := serverURL(args[0])
	if err != nil {
		return err
	}
	fmt.Fprint(os.Stderr, "Paste the key from your patient page: ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	key := strings.TrimSpace(line)
	if key == "" {
		return errors.New("no key given")
	}
	if err := update(cfg.Dir, func(s *state) { s.Server, s.Key = server, key }); err != nil {
		return err
	}
	log.Printf("connected to %s", server)
	return nil
}

// serverURL checks the overlay's address. Doses and the key travel over https,
// or stay on this computer.
func serverURL(address string) (string, error) {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return "", errors.New("write the server as https://HOST")
	}
	if !config.Private(u) {
		return "", errors.New("the server must use https, unless it runs on this computer")
	}
	return u.Scheme + "://" + u.Host, nil
}

// signIn takes over the CareLink sign-in that the login script saved.
func signIn(cfg settings, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: glucose-agent signin PATH/TO/logindata.json")
	}
	login, err := readLogin(args[0])
	if err != nil {
		return err
	}
	if err := update(cfg.Dir, func(s *state) { s.CareLink = login }); err != nil {
		return err
	}
	log.Printf("CareLink sign-in saved. Delete %s, because the agent keeps its own copy.", args[0])
	return nil
}

func run(cfg settings, args []string) error {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	days := flags.Int("days", 14, "how many days back to send")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *days < 1 {
		return errors.New("days must be 1 or more")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return send(ctx, cfg, *days)
}
