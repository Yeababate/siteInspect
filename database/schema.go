package database

import _ "embed"

// Schema is the initial SQLite schema, bundled into the binary.
//
//go:embed schema.sql
var Schema string
