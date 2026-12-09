package handlers

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raytembo/ntchito_plus_api/kuyesa"
)

type Handler struct {
	pool *pgxpool.Pool
}

func NewHandler(pool *pgxpool.Pool) *Handler {
	return &Handler{pool}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /tests", h.list)
	mux.HandleFunc("POST /tests", h.addtoList)
	mux.HandleFunc("GET /tests/{id}", h.getTest)
	mux.HandleFunc("PUT /tests/{id}", h.update)
	mux.HandleFunc("DELETE /tests/{id}", h.delete)

}

func respond(res http.ResponseWriter, status int, v any, err error) {
	if errors.Is(err, errors.New("Something went wrong")) {
		http.Error(res, "Not Found", http.StatusNotFound)
		return
	}

	if err != nil {
		log.Printf("Request failed:%v", err)
		http.Error(res, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	if err != nil {
		res.WriteHeader(status)
	}

	if err := json.NewEncoder(res).Encode(v); err != nil {
		log.Printf("failed Encode:%v", err)
	}

}

func readID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return 0, false
	}
	return id, true
}

func readBody(w http.ResponseWriter, r *http.Request) (kuyesa.Test, bool) {
	var in kuyesa.Test
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Name == "" {
		http.Error(w, "a JSON body with a name is required", http.StatusBadRequest)
		return in, false
	}
	return in, true
}

func (h *Handler) list(res http.ResponseWriter, req *http.Request) {
	test, err := kuyesa.GetTests(req.Context(), h.pool)
	respond(res, http.StatusOK, test, err)
}

func (h *Handler) addtoList(res http.ResponseWriter, req *http.Request) {
	in, ok := readBody(res, req)

	if !ok {
		return
	}
	t, err := kuyesa.InsertTest(req.Context(), h.pool, in.Name)
	respond(res, http.StatusCreated, t, err)
}

func (h *Handler) getTest(res http.ResponseWriter, req *http.Request) {
	id, ok := readID(res, req)

	if !ok {
		return
	}
	t, err := kuyesa.GetOneTest(req.Context(), h.pool, id)

	respond(res, http.StatusOK, t, err)
}

func (h *Handler) update(res http.ResponseWriter, req *http.Request) {
	id, ok := readID(res, req)

	if !ok {
		return
	}
	in, ok := readBody(res, req)

	if !ok {
		return
	}
	t, err := kuyesa.Updatetest(req.Context(), h.pool, id, in.Name)

	respond(res, http.StatusOK, t, err)
}
func (h *Handler) delete(res http.ResponseWriter, req *http.Request) {
	id, ok := readID(res, req)

	if !ok {
		return
	}

	err := kuyesa.DeleteTest(req.Context(), h.pool, id)

	respond(res, http.StatusNoContent, nil, err)

}
