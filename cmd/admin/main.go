package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/naskung/api-trackbatch/internal/backoffice"
	"github.com/naskung/api-trackbatch/internal/config"
	"github.com/naskung/api-trackbatch/internal/storage"
)

const usage = `usage:
  admin add-user -username NAME [-role owner|admin|support]   password from stdin
  admin set-password -username NAME                            password from stdin
  admin set-role -username NAME -role owner|admin|support
  admin enable -username NAME
  admin disable -username NAME
  admin list-users
`

func main() {
	if err := config.LoadDotEnv(".env"); err != nil {
		fmt.Fprintln(os.Stderr, "load .env:", err)
		os.Exit(1)
	}
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		os.Exit(1)
	}
	ctx := context.Background()
	store, err := storage.Open(ctx, cfg.DatabasePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer store.Close()
	if err := run(ctx, store, os.Args[1:], terminalPassword(os.Stdin, os.Stderr), os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		store.Close()
		os.Exit(1)
	}
	fmt.Fprintf(os.Stdout, "back office: %s\n", cfg.AdminPath)
}

type passwordSource func(prompt string) (string, error)

func run(ctx context.Context, store *storage.Store, args []string, password passwordSource, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	command, rest := args[0], args[1:]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	username := flags.String("username", "", "")
	role := flags.String("role", "", "")
	if err := flags.Parse(rest); err != nil {
		return fmt.Errorf("%v\n%s", err, usage)
	}
	now := time.Now()
	find := func() (storage.AdminUser, error) {
		user, ok, err := store.AdminByUsername(ctx, *username)
		if err != nil {
			return user, err
		}
		if !ok {
			return user, fmt.Errorf("no back office user %q", *username)
		}
		return user, nil
	}
	switch command {
	case "add-user":
		if *role == "" {
			*role = backoffice.RoleSupport
		}
		if !backoffice.ValidUsername(*username) {
			return errors.New("username must be 3-64 characters of A-Z, a-z, 0-9, '.', '_' or '-'")
		}
		if !backoffice.ValidRole(*role) {
			return fmt.Errorf("role must be one of %s", strings.Join(backoffice.Roles, ", "))
		}
		hash, err := newPassword(password)
		if err != nil {
			return err
		}
		user, err := store.CreateAdmin(ctx, *username, hash, *role, now)
		if errors.Is(err, storage.ErrDuplicateUsername) {
			return fmt.Errorf("user %q already exists; use set-password", *username)
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "created %s (%s)\n", user.Username, user.Role)
	case "set-password":
		user, err := find()
		if err != nil {
			return err
		}
		hash, err := newPassword(password)
		if err != nil {
			return err
		}
		if err := store.SetAdminPassword(ctx, user.ID, hash, now); err != nil {
			return err
		}
		if err := store.DeleteAdminSessions(ctx, user.ID, ""); err != nil {
			return err
		}
		fmt.Fprintf(out, "password changed for %s; signed out everywhere\n", user.Username)
	case "set-role", "enable", "disable":
		user, err := find()
		if err != nil {
			return err
		}
		nextRole, disabled := user.Role, user.Disabled
		switch command {
		case "set-role":
			if !backoffice.ValidRole(*role) {
				return fmt.Errorf("role must be one of %s", strings.Join(backoffice.Roles, ", "))
			}
			nextRole = *role
		case "enable":
			disabled = false
		case "disable":
			disabled = true
		}
		if user.Role == backoffice.RoleOwner && !user.Disabled && (nextRole != backoffice.RoleOwner || disabled) {
			owners, err := store.CountActiveAdmins(ctx, backoffice.RoleOwner)
			if err != nil {
				return err
			}
			if owners <= 1 {
				return errors.New("keep at least one active owner")
			}
		}
		if err := store.UpdateAdmin(ctx, user.ID, nextRole, disabled, now); err != nil {
			return err
		}
		state := "active"
		if disabled {
			state = "disabled"
		}
		fmt.Fprintf(out, "%s: %s, %s\n", user.Username, nextRole, state)
	case "list-users":
		users, err := store.Admins(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "USERNAME\tROLE\tSTATE\tCREATED")
		for _, u := range users {
			state := "active"
			if u.Disabled {
				state = "disabled"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", u.Username, u.Role, state, u.CreatedAt.Format(time.DateOnly))
		}
		tw.Flush()
	default:
		return errors.New(usage)
	}
	return nil
}

func newPassword(password passwordSource) (string, error) {
	first, err := password("Password: ")
	if err != nil {
		return "", err
	}
	if !backoffice.ValidPassword(first) {
		return "", fmt.Errorf("password must be %d-200 characters", backoffice.MinPasswordLength)
	}
	return backoffice.HashPassword(first)
}

func terminalPassword(in *os.File, prompt io.Writer) passwordSource {
	reader := bufio.NewReader(in)
	return func(text string) (string, error) {
		if info, err := in.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			fmt.Fprint(prompt, text)
			echo(in, false)
			defer func() {
				echo(in, true)
				fmt.Fprintln(prompt)
			}()
		}
		line, err := reader.ReadString('\n')
		if err != nil && (!errors.Is(err, io.EOF) || line == "") {
			return "", errors.New("no password given on stdin")
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
}

func echo(in *os.File, on bool) {
	mode := "-echo"
	if on {
		mode = "echo"
	}
	cmd := exec.Command("stty", mode)
	cmd.Stdin = in
	cmd.Run()
}
