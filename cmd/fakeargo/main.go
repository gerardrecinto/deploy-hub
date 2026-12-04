// fakeargo answers the two Argo CD calls deploy-hub makes, for the local demo.
// An app whose name is in FAIL_APPS reports Degraded. Everything else is Healthy.
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
)

func main() {
	bad := map[string]bool{}
	for _, a := range strings.Split(os.Getenv("FAIL_APPS"), ",") {
		if a != "" {
			bad[a] = true
		}
	}
	http.HandleFunc("/api/v1/applications/", func(w http.ResponseWriter, r *http.Request) {
		app := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/applications/"), "/sync")
		if r.Method == http.MethodPost {
			log.Printf("sync %s", app)
			fmt.Fprint(w, "{}")
			return
		}
		h := "Healthy"
		if bad[app] {
			h = "Degraded"
		}
		fmt.Fprintf(w, `{"status":{"sync":{"status":"Synced"},"health":{"status":%q}}}`, h)
	})
	addr := ":8080"
	if v := os.Getenv("ADDR"); v != "" {
		addr = v
	}
	log.Printf("fakeargo on %s", addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}
