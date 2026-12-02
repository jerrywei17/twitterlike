// Package migrations 把 SQL migration 嵌入 binary。
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
