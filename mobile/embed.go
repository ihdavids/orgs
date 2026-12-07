// Package mobile is the phone app, served at /m/ (internal/app/orgs/mobile.go).
//
// Plain files, no build step: ES modules, one stylesheet, a service worker.
// The whole app is about 60 KB, which matters more on a phone than anywhere
// else - it is what a cold start on a weak signal has to fetch, and what the
// service worker keeps so that the next start fetches nothing. The guide is
// docs/mobile.org; the notes for working on it are docs/claude/mobile.md.
package mobile

import "embed"

//go:embed index.html app.css sw.js manifest.webmanifest *.png js
var Content embed.FS
