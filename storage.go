package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"

	_ "github.com/lib/pq"
)

const upsert = " ON CONFLICT(k) DO UPDATE SET v=excluded.v"

func openStore(path string, readOnly bool) (*sql.DB, error) {
	driver := "sqlite3"
	if path == "env:postgres" {
		path = os.Getenv("SINGUI_POSTGRES")
		if !strings.HasPrefix(path, "postgres://") && !strings.HasPrefix(path, "postgresql://") {
			return nil, errors.New("请设置 SINGUI_POSTGRES 连接地址")
		}
		driver = "postgres"
	} else if readOnly {
		path = "file:" + path + "?mode=ro"
	}
	db, err := sql.Open(driver, path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if !readOnly {
		schema := "CREATE TABLE IF NOT EXISTS kv(k TEXT PRIMARY KEY,v BYTEA);CREATE TABLE IF NOT EXISTS series(t BIGINT PRIMARY KEY,up DOUBLE PRECISION,down DOUBLE PRECISION);CREATE TABLE IF NOT EXISTS samples(t BIGINT PRIMARY KEY,cpu DOUBLE PRECISION,mem DOUBLE PRECISION,conns BIGINT,users BIGINT)"
		if driver == "sqlite3" {
			schema = "PRAGMA journal_mode=WAL;" + strings.Replace(schema, "BYTEA", "BLOB", 1)
		}
		if _, err = db.Exec(schema); err != nil {
			db.Close()
			return nil, err
		}
	}
	return db, nil
}
func (p *Panel) saveValue(k string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = p.db.Exec("INSERT INTO kv VALUES($1,$2)"+upsert, k, data)
	return err
}

type snapshot struct {
	Samples []sample
	Format  string
	Values  map[string][]byte
	Series  []Point
}

func snapshotDB(db *sql.DB) (snapshot, error) {
	snap := snapshot{Format: "singui/1", Values: map[string][]byte{}}
	tx, err := db.Begin()
	if err != nil {
		return snap, err
	}
	defer tx.Rollback()
	rows, err := tx.Query("SELECT k,v FROM kv")
	if err != nil {
		return snap, err
	}
	for rows.Next() {
		var k string
		var v []byte
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return snap, err
		}
		snap.Values[k] = v
	}
	if err := rows.Err(); err != nil {
		return snap, err
	}
	rows, err = tx.Query("SELECT t,up,down FROM series ORDER BY t")
	if err != nil {
		return snap, err
	}
	for rows.Next() {
		var x Point
		if err := rows.Scan(&x.Time, &x.Up, &x.Down); err != nil {
			rows.Close()
			return snap, err
		}
		snap.Series = append(snap.Series, x)
	}
	if err := rows.Err(); err != nil {
		return snap, err
	}
	rows, err = tx.Query("SELECT t,cpu,mem,conns,users FROM samples ORDER BY t")
	if err != nil {
		return snap, err
	}
	for rows.Next() {
		var s sample
		if err := rows.Scan(&s.Time, &s.CPU, &s.Memory, &s.Connections, &s.Users); err != nil {
			rows.Close()
			return snap, err
		}
		snap.Samples = append(snap.Samples, s)
	}
	if err := rows.Err(); err != nil {
		return snap, err
	}
	return snap, tx.Commit()
}
func transferDB(path, file string, export bool) error {
	db, err := openStore(path, export)
	if err != nil {
		return err
	}
	defer db.Close()
	if export {
		data, err := snapshotDB(db)
		if err != nil {
			return err
		}
		out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		if err = json.NewEncoder(out).Encode(data); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	var snap snapshot
	raw, err := io.ReadAll(io.LimitReader(f, (256<<20)+1))
	if err != nil || len(raw) > 256<<20 {
		return errors.New("备份文件过大或无法读取")
	}
	if strings.HasSuffix(file, ".enc") {
		raw, err = decryptBackup(raw)
		if err != nil {
			return err
		}
	}
	if err = json.Unmarshal(raw, &snap); err != nil {
		return err
	}
	if snap.Format != "singui/1" || len(snap.Values["password"]) == 0 {
		return errors.New("备份格式无效")
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRow("SELECT (SELECT COUNT(*) FROM kv)+(SELECT COUNT(*) FROM series)+(SELECT COUNT(*) FROM samples)").Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return errors.New("请恢复到空数据库")
	}
	for k, v := range snap.Values {
		if _, err = tx.Exec("INSERT INTO kv VALUES($1,$2)", k, v); err != nil {
			return err
		}
	}
	for _, x := range snap.Series {
		if _, err = tx.Exec("INSERT INTO series VALUES($1,$2,$3)", x.Time, x.Up, x.Down); err != nil {
			return err
		}
	}
	for _, x := range snap.Samples {
		if _, err = tx.Exec("INSERT INTO samples VALUES($1,$2,$3,$4,$5)", x.Time, x.CPU, x.Memory, x.Connections, x.Users); err != nil {
			return err
		}
	}
	return tx.Commit()
}
