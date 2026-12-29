// Command overlay runs the glucose and dosing overlay.
//
//	overlay serve                       run the API and web client
//	overlay sync                        pull every linked source once
//	overlay adduser EMAIL NAME ROLE     add a user; the password comes from OVERLAY_PASSWORD or stdin
//	overlay passwd EMAIL                change a password the same way and sign the user out
//	overlay deluser EMAIL               delete a user and all their data
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"afterdose/internal/api"
	"afterdose/internal/config"
	"afterdose/internal/model"
	"afterdose/internal/source"
	"afterdose/internal/source/carelink"
	"afterdose/internal/source/dexcom"
	"afterdose/internal/source/pens"
	"afterdose/internal/store"
	"afterdose/internal/syncer"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	key, err := cfg.Key()
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.DatabaseURL, key)
	if err != nil {
		return err
	}
	sources := source.NewRegistry(append(pens.All(),
		dexcom.New(cfg.Dexcom.OAuth(cfg.CallbackURL("dexcom")), cfg.Dexcom),
		carelink.New(cfg.CareLink.OAuth(cfg.CallbackURL("carelink")), cfg.CareLink),
	)...)
	sync := syncer.New(st, sources, cfg.Overlap, cfg.Backfill)

	commands := map[string]func(args []string) error{
		"serve": func([]string) error {
			log.Printf("listening on %s", cfg.Addr)
			return server(cfg.Addr, api.New(api.Deps{Store: st, Sources: sources, Syncer: sync, Config: cfg})).ListenAndServe()
		},
		"sync": func([]string) error {
			return sync.All(context.Background())
		},
		"adduser": func(args []string) error {
			return addUser(st, args)
		},
		"passwd": func(args []string) error {
			return setPassword(st, args)
		},
		"deluser": func(args []string) error {
			return deleteUser(st, args)
		},
	}
	name, params := "", []string{}
	if len(args) > 0 {
		name, params = args[0], args[1:]
	}
	command, ok := commands[name]
	if !ok {
		return fmt.Errorf("usage: overlay serve | sync | adduser EMAIL NAME ROLE | passwd EMAIL | deluser EMAIL")
	}
	return command(params)
}

// server drops a client that sends too slowly. Responses have no limit, because
// a patient's first sync can take minutes.
func server(addr string, handler http.Handler) *http.Server {
	return &http.Server{Addr: addr, Handler: handler,
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute}
}

// roles maps the adduser argument to a role.
var roles = map[string]model.Role{"patient": model.Patient, "clinician": model.Clinician}

func addUser(st *store.Store, args []string) error {
	if len(args) != 3 {
		return fmt.Errorf("usage: overlay adduser EMAIL NAME patient|clinician")
	}
	role, ok := roles[args[2]]
	if !ok {
		return fmt.Errorf("role must be patient or clinician")
	}
	hash, err := passwordHash()
	if err != nil {
		return err
	}
	user := model.User{Email: args[0], Name: args[1], Role: role, PasswordHash: hash}
	if err := st.CreateUser(&user); err != nil {
		return err
	}
	log.Printf("added %s %s (id %d)", user.Role, user.Email, user.ID)
	return nil
}

func setPassword(st *store.Store, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: overlay passwd EMAIL")
	}
	hash, err := passwordHash()
	if err != nil {
		return err
	}
	if err := st.SetPassword(args[0], hash); err != nil {
		return err
	}
	log.Printf("changed the password of %s and signed them out", args[0])
	return nil
}

func deleteUser(st *store.Store, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: overlay deluser EMAIL")
	}
	if err := st.DeleteUser(args[0]); err != nil {
		return err
	}
	log.Printf("deleted %s and all their data", args[0])
	return nil
}

func passwordHash() (string, error) {
	pass, err := password()
	if err != nil {
		return "", err
	}
	return api.HashPassword(pass)
}

// password reads OVERLAY_PASSWORD, or the first line of stdin when it is unset.
// Stdin lets kubectl exec -i pass it to a container that has no shell.
func password() (string, error) {
	if pass := os.Getenv("OVERLAY_PASSWORD"); pass != "" {
		return pass, nil
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
