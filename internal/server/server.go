package server

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"

	"github.com/autobasix/autobasix-bridge/internal/printer"
	"github.com/rs/cors"
)

type Server struct {
	port string
}

func NewServer(port string) *Server {
	return &Server{port: port}
}

// AntiCSRF Middleware ensures the request was made intentionally via code
// by enforcing the application/json content type (which triggers CORS preflight).
func antiCSRF(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" || r.Method == "PUT" {
			contentType := r.Header.Get("Content-Type")
			if contentType != "application/json" {
				http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
				return
			}
		}
		next.ServeHTTP(w, r)
	}
}

func (s *Server) Start() error {
	mux := http.NewServeMux()

	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "ok",
			"version": "1.0.0",
			"app":     "Autobasix Print Bridge",
		})
	})

	mux.HandleFunc("/printers", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		printers, err := printer.GetPrinters()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"printers": printers,
		})
	})

	mux.HandleFunc("/print", antiCSRF(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var req printer.PrintRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Bad request", http.StatusBadRequest)
			return
		}

		if err := printer.Print(req); err != nil {
			log.Printf("Print error: %v", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"status": "printed"})
	}))

	c := cors.New(cors.Options{
		AllowOriginFunc: func(origin string) bool {
			// 1. Permitir dominios de producción Autobasix
			if origin == "https://autobasix.com" || origin == "https://app.autobasix.com" || origin == "https://pos.autobasix.com" {
				return true
			}
			// 1b. Permitir cualquier subdominio dinámico en producción (ej: tenant.autobasix.com)
			if len(origin) > 18 && origin[len(origin)-14:] == ".autobasix.com" {
				return true
			}

			// 2. Permitir desarrollo local genérico (localhost y dominios .local)
			if origin == "http://localhost:3000" || origin == "http://127.0.0.1:3000" {
				return true
			}
			if len(origin) > 14 && origin[len(origin)-6:] == ".local" { // ej: http://autobasix.local
				return true
			}
			if len(origin) > 19 && origin[len(origin)-11:] == ".local:3000" { // ej: http://autobasix.local:3000
				return true
			}

			// 3. Permitir peticiones desde la red local (LAN) para iPads/Tablets
			// Esto es vital para que un iPad corriendo el front de un servidor dev en la red local
			// pueda imprimir hacia la IP local del bridge.
			// Ejemplos permitidos: http://192.168.1.100:3000, http://10.0.0.5:3000
			if len(origin) > 7 && origin[:7] == "http://" {
				ipPart := origin[7:] // remove http://
				if len(ipPart) > 8 && ipPart[:8] == "192.168." {
					return true
				}
				if len(ipPart) > 3 && ipPart[:3] == "10." {
					return true
				}
				// Permitir rango 172.16.x.x - 172.31.x.x (simplificado)
				if len(ipPart) > 4 && ipPart[:4] == "172." {
					return true
				}
			}

			return false
		},
		AllowedMethods:   []string{"GET", "POST", "OPTIONS"},
		AllowedHeaders:   []string{"Content-Type", "Authorization", "X-Requested-With"},
		AllowCredentials: true,
		Debug:            false,
	})

	handler := c.Handler(mux)

	log.Printf("Starting Autobasix Print Bridge on :%s", s.port)
	return http.ListenAndServe(fmt.Sprintf(":%s", s.port), handler)
}
