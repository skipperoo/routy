package main

import (
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/skipperoo/routy"
)

type User struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type CreateUser struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func main() {
	users := routy.NewRouter().
		AddHandler("GET /{id}", getUser, routy.WithDoc(routy.Doc{
			Summary: "Get a user", Tags: []string{"users"}, Response: User{},
		})).
		AddHandler("POST /", createUser, routy.WithDoc(routy.Doc{
			Summary: "Create a user", Tags: []string{"users"},
			Request: CreateUser{}, Response: User{}, Status: http.StatusCreated,
		})).
		Finalize()

	api := routy.NewRouter().
		AddHandler("GET /health", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) }).
		AddSubroute("/users/", users).
		EnableDocs(routy.DocsFromEnv()). // no-op unless ROUTY_DOCS_ENABLED=true
		Finalize()

	log.Fatal(http.ListenAndServe(":8080", api))
}

func getUser(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("Content-Type", "application/json")
	json.NewEncoder(w).Encode(User{ID: r.PathValue("id"), Name: "Leo", CreatedAt: time.Now()})
}

func createUser(w http.ResponseWriter, r *http.Request) {
	var in CreateUser
	json.NewDecoder(r.Body).Decode(&in)
	w.WriteHeader(http.StatusCreated)
	w.Header().Add("Content-Type", "application/json")
	json.NewEncoder(w).Encode(User{ID: "1", Name: in.Name, Email: in.Email, CreatedAt: time.Now()})
}
