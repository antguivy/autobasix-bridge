package cloud

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/autobasix/autobasix-bridge/internal/config"
	"github.com/autobasix/autobasix-bridge/internal/jobs"
	"github.com/autobasix/autobasix-bridge/internal/printer"
)

func TestCleanThermalTextAndDifferentialComanda(t *testing.T) {
	cleaned := CleanThermalText("Café con Niño — 20° • “Especial”")
	if cleaned != `Cafe con Nino - 20o - "Especial"` {
		t.Fatalf("unexpected cleaned text: %q", cleaned)
	}

	order := Order{
		ID:             "ord-12345678",
		DocumentNumber: "NV01-42",
		TableNumber:    FlexibleString("Terraza 7"),
		CustomerName:   "José Pérez",
		Items: []OrderItem{
			{
				ID:       "oi-1",
				Quantity: 2,
				Variant: OrderVariant{
					ProductName: "Ceviche Clásico",
					Name:        "Único",
				},
				Modifiers: []OrderModifier{
					{OptionNameSnapshot: "Sin picante"},
				},
			},
		},
	}
	ticket := FulfillmentTicket{
		ID:           "tkt-1",
		OrderID:      order.ID,
		TicketNumber: 3,
		Items: []TicketItem{
			{
				ID:            "ti-1",
				OrderItemID:   "oi-1",
				Quantity:      2,
				ActionType:    "NEW",
				ProductName:   "Ceviche Clásico",
				VariantName:   "Único",
				NotesSnapshot: "Para llevar",
			},
		},
		RoutingZone: &RoutingZone{
			ID:          "z-1",
			Name:        "Cocina Fría",
			PrinterType: "network",
			PrinterIP:   "192.168.1.50:9100",
		},
	}

	raw := BuildDifferentialComandaTicket(order, ticket, 48, "Autobasix Bistro", true)
	if !bytes.Contains(raw, []byte("COMANDA #3")) {
		t.Fatalf("expected COMANDA #3 in ESC/POS payload")
	}
	if !bytes.Contains(raw, []byte("(ADICION)")) {
		t.Fatalf("expected (ADICION) header in ESC/POS payload")
	}
	if !bytes.Contains(raw, []byte("ZONA: COCINA FRIA")) {
		t.Fatalf("expected ZONA: COCINA FRIA in ESC/POS payload")
	}
	if !bytes.Contains(raw, []byte("[NUEVO] 2x Ceviche Clasico")) {
		t.Fatalf("expected normalized item line in ESC/POS payload")
	}
	if !bytes.Contains(raw, []byte("Nota: Para llevar")) {
		t.Fatalf("expected item note in ESC/POS payload")
	}
	if !bytes.Contains(raw, []byte("MESA: Terraza 7")) {
		t.Fatalf("expected MESA: Terraza 7 in ESC/POS payload")
	}
}

func TestCloudRelayPairAndSSEDispatch(t *testing.T) {
	streamReady := make(chan struct{})
	var closeStream sync.Once
	stopStream := make(chan struct{})

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/device-login":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["pairing_code"] != "A7B9K2" {
				http.Error(w, "invalid code", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{
				"access_token": "jwt-device-1",
				"workspace_id": "ws-1",
				"branch_id":    "br-1",
			})

		case "/api/v1/sse/stream":
			if r.Header.Get("Authorization") != "Bearer jwt-device-1" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			flusher, _ := w.(http.Flusher)

			fmt.Fprintf(w, "id: 170000-0\nevent: print:job\ndata: {\"order_id\":\"ord-99\",\"branch_id\":\"br-1\",\"job_type\":\"COMANDA\",\"is_training\":false}\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			closeStream.Do(func() { close(streamReady) })

			select {
			case <-r.Context().Done():
			case <-stopStream:
			}

		case "/api/v1/orders/ord-99":
			_, _ = w.Write([]byte(`{"id":"ord-99","document_number":"NV01-099","table_number":"5","items":[{"id":"oi-99","quantity":1,"variant":{"product_name":"Lomo Saltado","name":"Único"}}]}`))

		case "/api/v1/orders/ord-99/tickets":
			port := 9105
			_ = json.NewEncoder(w).Encode([]FulfillmentTicket{
				{
					ID:           "tkt-99",
					OrderID:      "ord-99",
					TicketNumber: 12,
					Items: []TicketItem{
						{
							ID:          "ti-99",
							OrderItemID: "oi-99",
							Quantity:    1,
							ActionType:  "NEW",
							ProductName: "Lomo Saltado",
							VariantName: "Único",
						},
					},
					RoutingZone: &RoutingZone{
						ID:          "z-cocina",
						Name:        "Cocina",
						PrinterType: "network",
						PrinterIP:   "192.168.1.77",
						PrinterPort: &port,
					},
				},
			})

		default:
			http.NotFound(w, r)
		}
	}))
	defer func() {
		close(stopStream)
		apiSrv.Close()
	}()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	jobStore := jobs.NewStore("")
	relay := NewRelay(cfgPath, config.LoadFrom(cfgPath), jobStore)

	printedCh := make(chan printer.PrintRequest, 2)
	relay.printFn = func(req printer.PrintRequest) error {
		printedCh <- req
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	st, err := relay.Pair(ctx, PairRequest{
		APIURL:       apiSrv.URL,
		PairingCode:  "a7b9k2",
		PrinterWidth: 48,
	})
	if err != nil {
		t.Fatalf("Pair failed: %v", err)
	}
	if !st.Paired || st.WorkspaceID != "ws-1" {
		t.Fatalf("unexpected pair status: %+v", st)
	}

	select {
	case req := <-printedCh:
		if req.JobID != "comanda:tkt-99" {
			t.Fatalf("expected deterministic JobID comanda:tkt-99, got %q", req.JobID)
		}
		if req.Type != "network" || req.Target != "192.168.1.77:9105" {
			t.Fatalf("unexpected printer route: type=%s target=%s", req.Type, req.Target)
		}
		decoded, err := base64.StdEncoding.DecodeString(req.Data)
		if err != nil {
			t.Fatalf("invalid base64 payload: %v", err)
		}
		if !strings.Contains(string(decoded), "COMANDA #12") || !strings.Contains(string(decoded), "Lomo Saltado") || !strings.Contains(string(decoded), "MESA: 5") {
			t.Fatalf("unexpected ESC/POS content: %q", string(decoded))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Cloud Relay print dispatch")
	}

	<-streamReady
	finalSt := relay.Status()
	if finalSt.EventsProcessed != 1 || finalSt.LastEventID != "170000-0" {
		t.Fatalf("unexpected relay stats: %+v", finalSt)
	}

	unpaired := relay.Unpair()
	if unpaired.Paired || unpaired.Enabled {
		t.Fatalf("expected unpaired status after Unpair(), got %+v", unpaired)
	}
}
