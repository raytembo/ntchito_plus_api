package kuyesa

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Test struct {
	ID   int    `db:"id" json:"id"`
	Name string `db:"name" json:"name"`
}

func CreateTest(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
    CREATE TABLE IF NOT EXISTS test (
     id SERIAL PRIMARY KEY,
     name TEXT NOT NULL
    )
   `)
	if err != nil {
		return fmt.Errorf(" failed to create table: %w", err)
	}

	fmt.Println("Table Exists")
	return nil
}

func GetTests(ctx context.Context, pool *pgxpool.Pool) ([]Test, error) {
	rows, err := pool.Query(ctx, "SELECT id, name FROM test")
	if err != nil {
		return nil, fmt.Errorf("failed to query tests: %w", err)
	}

	tests, err := pgx.CollectRows(rows, pgx.RowToStructByName[Test])
	if err != nil {
		return nil, fmt.Errorf("failed to collect tests: %w", err)
	}

	return tests, nil
}

func GetOneTest(ctx context.Context, pool *pgxpool.Pool, id int) (Test, error) {
	rows, err := pool.Query(ctx, "SELECT id,name FROM test")
	if err != nil {
		return Test{}, fmt.Errorf("Failed to get the record: %w", err)
	}
	test, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[Test])

	if err != nil {
		return Test{}, fmt.Errorf("failed to get the record: %w", err)
	}
	return test, nil
}

func InsertTest(ctx context.Context, pool *pgxpool.Pool, name string) (Test, error) {
	rows, err := pool.Query(ctx,
		"INSERT INTO test (name) VALUES ($1) RETURNING id,name", name)

	if err != nil {
		return Test{}, fmt.Errorf("Failed to insert; %w", err)
	}
	t, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[Test])
	if err != nil {
		return Test{}, fmt.Errorf("Error Failed to read: %w", err)
	}
	return t, nil
}

func Updatetest(ctx context.Context, pool *pgxpool.Pool, id int, name string) (Test, error) {
	rows, err := pool.Query(ctx, " UPDATE test SET name = $1 WHERE id=$2 RETURNING id,name", name, id)

	if err != nil {
		return Test{}, fmt.Errorf("Failed:%w", err)
	}

	t, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[Test])

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Test{}, errors.New("Test not found")
		}
		return Test{}, fmt.Errorf("")
	}
	return t, nil
}

func DeleteTest(ctx context.Context, pool *pgxpool.Pool, id int) error {
	tag, err := pool.Exec(ctx, "DELETE FROM test WHERE id=$1", id)

	if err != nil {
		return fmt.Errorf("Failed to Delete: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return errors.New("Test not Found")
	}
	return nil
}
