package database

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"log"
	"regexp"
	"time"

	"gorm.io/gorm"
)

// Copias de db/init.sql y db/seed_demo.sql. El contexto de build del backend
// es ./backend, así que no se pueden embeber desde ../db. schema_test.go
// falla si las copias se desincronizan de los originales.
//
//go:embed schema/init.sql
var initSQL string

//go:embed schema/seed_demo.sql
var seedDemoSQL string

// init.sql empieza con "DROP SCHEMA public CASCADE" para el entrypoint de
// Docker. El backend nunca debe borrar datos: esas sentencias se quitan antes
// de ejecutarlo (además, solo se ejecuta sobre una base sin tablas).
var reSchemaPublic = regexp.MustCompile(`(?im)^[ \t]*(DROP|CREATE)[ \t]+SCHEMA[ \t]+public\b[^;]*;[ \t]*\r?$`)

// Clave arbitraria del advisory lock: evita que dos réplicas inicialicen a la vez.
const lockInicializacion int64 = 0x52535531 // "RSU1"

// SQLInicial devuelve init.sql sin el DROP/CREATE del esquema public.
func SQLInicial() string {
	return reSchemaPublic.ReplaceAllString(initSQL, "")
}

// InicializarEsquema crea el esquema (db/init.sql) si la base no tiene tablas,
// y carga los datos demo (db/seed_demo.sql) si seedDemo es true y aún no hay
// usuarios. En una base ya inicializada no hace nada.
func InicializarEsquema(db *gorm.DB, seedDemo bool) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// Una sola conexión: el advisory lock es de sesión.
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", lockInicializacion); err != nil {
		return fmt.Errorf("advisory lock: %w", err)
	}
	defer conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1)", lockInicializacion)

	tablas, err := contar(ctx, conn, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public'`)
	if err != nil {
		return err
	}
	if tablas == 0 {
		log.Printf("[db] base vacía: creando esquema (db/init.sql)…")
		// Sin argumentos pgx usa el protocolo simple: el script entero viaja
		// en una sola consulta y Postgres lo aplica como una transacción
		// implícita (si una sentencia falla, no queda nada a medias).
		if _, err := conn.ExecContext(ctx, SQLInicial()); err != nil {
			return fmt.Errorf("init.sql: %w", err)
		}
		log.Printf("[db] esquema creado")
	} else {
		existe, err := contar(ctx, conn, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'RSU_Formato'`)
		if err != nil {
			return err
		}
		if existe == 0 {
			// Hay tablas, pero no son las de este sistema: no se toca nada.
			return fmt.Errorf("la base tiene %d tablas pero no el esquema RSU; revisa DB_NAME o ejecuta db/init.sql a mano", tablas)
		}
	}

	if !seedDemo {
		return nil
	}
	usuarios, err := contar(ctx, conn, `SELECT count(*) FROM "RSU_Usuario"`)
	if err != nil {
		return err
	}
	if usuarios > 0 {
		log.Printf("[db] DB_SEED_DEMO=true pero ya hay %d usuarios: no se cargan datos demo", usuarios)
		return nil
	}
	log.Printf("[db] cargando datos demo (db/seed_demo.sql)…")
	// seed_demo.sql trae su propio BEGIN/COMMIT.
	if _, err := conn.ExecContext(ctx, seedDemoSQL); err != nil {
		// Cierra la transacción abortada antes de devolver la conexión al pool.
		conn.ExecContext(context.Background(), "ROLLBACK")
		return fmt.Errorf("seed_demo.sql: %w", err)
	}
	log.Printf("[db] datos demo cargados")
	return nil
}

func contar(ctx context.Context, conn *sql.Conn, q string) (int64, error) {
	var n int64
	if err := conn.QueryRowContext(ctx, q).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}
