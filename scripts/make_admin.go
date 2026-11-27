package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"

	_ "modernc.org/sqlite"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Uso: go run make_admin.go <EmployeeID>")
		return
	}
	empID := os.Args[1]

	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "attendance.db"
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		log.Fatalf("Impossibile aprire il DB (%s): %v", dbPath, err)
	}
	defer db.Close()

	_, _ = db.Exec("ALTER TABLE employees ADD COLUMN is_admin INTEGER NOT NULL DEFAULT 0")

	res, err := db.Exec("UPDATE employees SET is_admin = 1 WHERE id = ?", empID)
	if err != nil {
		log.Fatalf("Errore aggiornamento: %v", err)
	}

	rows, _ := res.RowsAffected()
	if rows > 0 {
		fmt.Printf("Dipendente %s impostato come Amministratore con successo!\n", empID)
	} else {
		fmt.Printf("Nessun dipendente trovato con ID %s\n", empID)
	}
}
