// Package application updates garminctl itself.
package application

import (
	"net/http"
	"time"
)

// page is where a person finds the releases.
const page = "https://github.com/DevWolk/garminctl/releases"

// Releases is where the releases of garminctl are published.
type Releases struct {
	Client *http.Client
	// Newest answers with the newest release, and Files is the folder that has a
	// folder of files for every release.
	Newest, Files string
}

// GitHub is where they really are. A request that has not ended after ten minutes
// is given up. transport reaches the network.
func GitHub(transport http.RoundTripper) Releases {
	return Releases{
		Client: &http.Client{Timeout: 10 * time.Minute, Transport: transport},
		Newest: "https://api.github.com/repos/DevWolk/garminctl/releases/latest",
		Files:  page + "/download",
	}
}

// Build is what the running program knows about itself.
type Build struct {
	Version  string // of its release, such as v1.2.3
	Key      string // the public key of the releases, base64
	OS, Arch string
	// File finds the file of the program.
	File func() (string, error)
}

// Actions are the operations of the application feature, ready to call.
type Actions struct {
	Update UpdateAction
}

// New builds the actions.
func New(releases Releases, build Build) Actions {
	return Actions{Update: UpdateAction{releases: releases, build: build}}
}
