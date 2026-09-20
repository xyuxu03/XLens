package main

import (
	"context"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"
)

func main() {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, "postgres://xlens@127.0.0.1:5433/postgres?sslmode=disable")
	if err != nil {
		fmt.Println("connect:", err)
		os.Exit(1)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	for _, stmt := range os.Args[1:] {
		if _, err := conn.Exec(ctx, stmt); err != nil {
			fmt.Println("ERR:", stmt, err)
			os.Exit(1)
		}
	}
	fmt.Println("OK")
}
