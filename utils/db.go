package utils

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
)

func Connect(ctx context.Context) (*pgxpool.Pool, error) {
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file")
	}

	database_url := os.Getenv("DATABASE_URL")
	if database_url == "" {
		return nil, fmt.Errorf("Setup the DB URL Please")
	}

	pool, err := pgxpool.New(ctx, database_url)

	if err != nil {
		return nil, fmt.Errorf(" Unable to connect:%w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf(" Error:%w", err)
	}

	return pool, nil
}
