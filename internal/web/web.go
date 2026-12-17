package web

import "embed"

// Static contains the dependency-free browser UI.
//
//go:embed static/*
var Static embed.FS
