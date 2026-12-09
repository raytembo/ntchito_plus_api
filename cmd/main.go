package main

import (
	"context"
	"fmt"
	"log"
	"net/http"

	"github.com/raytembo/ntchito_plus_api/handlers"
	"github.com/raytembo/ntchito_plus_api/kuyesa"
	"github.com/raytembo/ntchito_plus_api/utils"
)

func main() {
	ctx := context.Background()

	pool, err := utils.Connect(ctx)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	if err := kuyesa.CreateTest(ctx, pool); err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()

	h := handlers.NewHandler(pool)
	h.RegisterRoutes(mux)

	log.Println("Listening on port :8090")
	log.Fatal(http.ListenAndServe(":8090", mux))
	fmt.Println("Welcome to Ntchito Plus API")
}
