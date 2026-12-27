package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode"
)

type Account struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Pre-account mappings were bound to this exact remote, never the current default.
var legacyAccount = Account{Name: "gdrive", Type: "drive"}

func (a Account) valid() bool {
	return a.Name != "" && a.Type != "" && !strings.HasPrefix(a.Name, "-") &&
		!strings.ContainsAny(a.Name, `:,\/`) && strings.IndexFunc(a.Name, func(r rune) bool { return !unicode.IsPrint(r) }) == -1
}

// Check before discovery, the shared gate for remote operations. Ignoring an
// override can silently change the account or include previously filtered files.
func checkRcloneEnv() error {
	for _, pair := range os.Environ() {
		key, val, _ := strings.Cut(pair, "=")
		if val == "" || !strings.HasPrefix(key, "RCLONE_") {
			continue
		}
		switch key {
		case "RCLONE_CONFIG", "RCLONE_CONFIG_PASS", "RCLONE_PASSWORD_COMMAND", "RCLONE_BWLIMIT":
		default:
			return errors.New("Drive requires file-based rclone settings. Remove unsupported RCLONE_ overrides before retrying.")
		}
	}
	return nil
}

func configured() ([]Account, error) {
	if err := checkRcloneEnv(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "rclone", "listremotes", "--json").Output()
	if err != nil {
		return nil, err
	}
	var accounts []Account
	if err := json.Unmarshal(raw, &accounts); err != nil {
		return nil, err
	}
	if accounts == nil {
		return nil, errors.New("Invalid rclone remote list")
	}
	return slices.DeleteFunc(accounts, func(a Account) bool { return !a.valid() }), nil
}

func defaultAccount(accounts []Account) *Account {
	if slices.Contains(accounts, legacyAccount) {
		return &legacyAccount
	}
	for _, a := range accounts {
		if a.Type == "drive" {
			return &a
		}
	}
	return nil
}

func require(account Account) (string, error) {
	accounts, err := configured()
	if err != nil {
		return "", err
	}
	if !slices.Contains(accounts, account) {
		return "", errors.New("Remote missing or changed. Check rclone or choose another remote in Drive.")
	}
	return account.Name + ":", nil
}
