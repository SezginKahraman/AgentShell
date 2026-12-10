package marketplace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writePackage bir paket klasörü yazar: files yola göre içeriktir.
func writePackage(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const validCompose = `services:
  db:
    image: postgres:16.6-alpine
    environment:
      POSTGRES_PASSWORD: ${DB_PASSWORD}
    ports:
      - "127.0.0.1::5432"
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U app"]
`

const validManifest = `apiVersion: agentshell.dev/v1
kind: Package
name: acme/postgres
version: 1.0.0
title: Postgres
description: Yerel Postgres.
publisher: Acme
tags: [database, sql]
icon: database
parameters:
  - name: DB_PASSWORD
    type: secret
    description: Veritabanı parolası
  - name: DB_NAME
    type: string
    default: app
requires:
  agentshell: ">=0.3.0"
  docker: true
permissions:
  network: [127.0.0.1]
provides:
  - type: app
    id: postgres
    compose: compose.yaml
    services: [db]
    ready:
      - service: db
        kind: docker_health
    connection:
      DATABASE_URL: "postgres://app:${DB_PASSWORD}@127.0.0.1:${port:db:5432}/${DB_NAME}"
    stop_policy: stop
`

func validFiles() map[string]string {
	return map[string]string{"agentshell-package.yaml": validManifest, "compose.yaml": validCompose}
}

// has bir sorun listesinde yolu ve iletiyi taşıyan bir sorun olup olmadığını söyler.
func has(problems []Problem, path, contains string) bool {
	for _, p := range problems {
		if p.Path == path && strings.Contains(p.Message, contains) {
			return true
		}
	}
	return false
}
