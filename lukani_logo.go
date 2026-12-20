/*
 *
 * Module:    bibdb_manager
 * Component:
 * - web
 *   - lukani_logo
 *
 * Lukani's logo, at the far right of the web UI's bar (Erik, 2026-12-15). lukani.svg is
 * a copy of logo/lukani.svg of the lukani project (the ring alone, on a transparent
 * background): a change is made there, and copied. It stands on a tile as the app's
 * own logo, with its white border, in the dark blue of Lukani's own tile (logo/lukani-tile.svg;
 * Erik, 2026-12-20: the green was hard to see on light blue), and is grey while the service is not connected to Lukani
 * (Erik, 2026-12-16).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 15.12.2026
 *
 */

package main

import (
	_ "embed"
	"encoding/base64"
	"html/template"
)

//go:embed lukani.svg
var lukaniLogoSVG []byte

// lukaniLogo is the logo as the address of an image: its masks' ids stay its own.
var lukaniLogo = template.URL("data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(lukaniLogoSVG))
