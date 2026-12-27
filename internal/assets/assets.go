package assets

import "embed"

//go:embed migrations/*.sql theme/default/* admin/*
var Files embed.FS
