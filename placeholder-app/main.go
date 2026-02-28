package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
)

// knownKeys are the env vars we always report. Any additional vars from the
// ConfigMap are captured automatically since envFrom injects all of them.
var knownKeys = []string{
	"NATS_HOST", "NATS_PORT",
	"REDIS_HOST", "REDIS_PORT",
	"LOG_LEVEL", "FEATURE_FLAGS",
}

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		info := make(map[string]string)

		// Always include known keys (even if empty)
		for _, k := range knownKeys {
			info[k] = os.Getenv(k)
		}

		// Also include any env var starting with APP_ (from appConfig.settings)
		// and any extra vars the user may have added via spec.env.
		for _, kv := range os.Environ() {
			parts := strings.SplitN(kv, "=", 2)
			key := parts[0]
			val := ""
			if len(parts) == 2 {
				val = parts[1]
			}
			if strings.HasPrefix(key, "APP_") {
				info[key] = val
			}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(info)
	})

	http.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "ok")
	})

	// /config returns ALL env vars — useful for debugging
	http.HandleFunc("/config", func(w http.ResponseWriter, r *http.Request) {
		all := make(map[string]string)
		for _, kv := range os.Environ() {
			parts := strings.SplitN(kv, "=", 2)
			if len(parts) == 2 {
				all[parts[0]] = parts[1]
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(all)
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	fmt.Printf("Listening on :%s\n", port)
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		fmt.Fprintf(os.Stderr, "server error: %v\n", err)
		os.Exit(1)
	}
}
