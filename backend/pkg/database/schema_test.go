package database

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func normalizar(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

// Las copias embebidas deben ser idénticas a db/*.sql (las que usa el
// docker-compose local). Si cambias una, copia el archivo a la otra ruta.
func TestCopiasSQLSincronizadas(t *testing.T) {
	for _, c := range []struct{ nombre, embebido string }{
		{"init.sql", initSQL},
		{"seed_demo.sql", seedDemoSQL},
	} {
		orig, err := os.ReadFile(filepath.Join("..", "..", "..", "db", c.nombre))
		if err != nil {
			t.Skipf("db/%s no disponible (build fuera del repo): %v", c.nombre, err)
		}
		if normalizar(string(orig)) != normalizar(c.embebido) {
			t.Errorf("backend/pkg/database/schema/%s difiere de db/%s: cópialo de nuevo", c.nombre, c.nombre)
		}
	}
}

func TestSQLInicialNoBorraElEsquema(t *testing.T) {
	sql := SQLInicial()
	if regexp.MustCompile(`(?i)\bDROP\s+SCHEMA\b`).MatchString(sql) {
		t.Fatal("SQLInicial conserva un DROP SCHEMA")
	}
	if !strings.Contains(sql, `CREATE TABLE IF NOT EXISTS "RSU_Formato"`) {
		t.Fatal("SQLInicial no contiene el esquema esperado")
	}
}
