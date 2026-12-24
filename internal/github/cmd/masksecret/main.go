package main

import (
	"fmt"
	"os"
	"strings"

	"gitgummy/internal/github"
)

func main() {
	secret := strings.TrimSpace(os.Getenv("GITGUMMY_GITHUB_CLIENT_SECRET"))
	if secret == "" {
		secret = github.ReadDotEnvSecret(".env")
	}
	if secret == "" {
		return
	}
	masked, err := github.EncodeClientSecret(secret)
	if err != nil {
		os.Exit(1)
	}
	fmt.Print(masked)
}
