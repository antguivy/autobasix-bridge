package cloud

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// FlexibleString unmarshals JSON strings, numbers, or null safely into a string.
type FlexibleString string

func (f *FlexibleString) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*f = ""
		return nil
	}
	if s[0] == '"' {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		*f = FlexibleString(str)
		return nil
	}
	*f = FlexibleString(s)
	return nil
}

// CleanThermalText normalizes UTF-8 text into clean 7-bit ASCII suitable for
// 8-bit ESC/POS thermal printers without codepage glitches.
func CleanThermalText(s string) string {
	if s == "" {
		return ""
	}
	replacer := strings.NewReplacer(
		"\u00A0", " ",
		"\u202F", " ",
		"\u2007", " ",
		"\u200B", " ",
		"\u3000", " ",
		"•", "-",
		"·", "-",
		"▪", "-",
		"—", "-",
		"–", "-",
		"−", "-",
		"“", `"`,
		"”", `"`,
		"«", `"`,
		"»", `"`,
		"‘", "'",
		"’", "'",
		"°", "o",
		"ñ", "n",
		"Ñ", "N",
	)
	s = replacer.Replace(s)
	decomposed := norm.NFD.String(s)

	var out strings.Builder
	out.Grow(len(decomposed))
	for _, r := range decomposed {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if (r >= 0x20 && r <= 0x7E) || r == '\n' || r == '\r' {
			out.WriteRune(r)
		} else {
			out.WriteByte('?')
		}
	}
	return out.String()
}

type EscPosBuilder struct {
	buf   bytes.Buffer
	width int
}

func NewEscPosBuilder(width int) *EscPosBuilder {
	if width != 32 && width != 48 {
		width = 48
	}
	b := &EscPosBuilder{width: width}
	b.Init()
	return b
}

func (b *EscPosBuilder) Init() *EscPosBuilder {
	b.buf.Write([]byte{0x1b, 0x40})
	return b
}

func (b *EscPosBuilder) Text(s string) *EscPosBuilder {
	b.buf.WriteString(CleanThermalText(s))
	return b
}

func (b *EscPosBuilder) TextLine(s string) *EscPosBuilder {
	return b.Text(s).Feed(1)
}

func (b *EscPosBuilder) Divider() *EscPosBuilder {
	return b.TextLine(strings.Repeat("-", b.width))
}

func (b *EscPosBuilder) Bold(on bool) *EscPosBuilder {
	v := byte(0)
	if on {
		v = 1
	}
	b.buf.Write([]byte{0x1b, 0x45, v})
	return b
}

func (b *EscPosBuilder) Align(pos string) *EscPosBuilder {
	var n byte
	switch pos {
	case "center":
		n = 1
	case "right":
		n = 2
	default:
		n = 0
	}
	b.buf.Write([]byte{0x1b, 0x61, n})
	return b
}

func (b *EscPosBuilder) Size(wMult, hMult int) *EscPosBuilder {
	var n byte
	if wMult == 2 {
		n |= 0x20
	}
	if hMult == 2 {
		n |= 0x10
	}
	b.buf.Write([]byte{0x1d, 0x21, n})
	return b
}

func (b *EscPosBuilder) Feed(lines int) *EscPosBuilder {
	for i := 0; i < lines; i++ {
		b.buf.WriteByte(0x0a)
	}
	return b
}

func (b *EscPosBuilder) Invert(on bool) *EscPosBuilder {
	v := byte(0)
	if on {
		v = 1
	}
	b.buf.Write([]byte{0x1d, 0x42, v})
	return b
}

func (b *EscPosBuilder) Beep(times, duration byte) *EscPosBuilder {
	b.buf.Write([]byte{0x1b, 0x42, times, duration})
	return b
}

func (b *EscPosBuilder) Cut() *EscPosBuilder {
	b.buf.Write([]byte{0x1d, 0x56, 0x41, 0x03})
	return b
}

func (b *EscPosBuilder) Bytes() []byte {
	return b.buf.Bytes()
}

type OrderVariant struct {
	Name        string `json:"name"`
	ProductName string `json:"product_name"`
}

type OrderModifier struct {
	OptionNameSnapshot string `json:"option_name_snapshot"`
}

type OrderItem struct {
	ID                string          `json:"id"`
	Quantity          float64         `json:"quantity"`
	Notes             string          `json:"notes"`
	LotNumberSnapshot string          `json:"lot_number_snapshot"`
	Variant           OrderVariant    `json:"variant"`
	Modifiers         []OrderModifier `json:"modifiers"`
}

type OrderCustomer struct {
	FullName string `json:"full_name"`
}

type Order struct {
	ID             string         `json:"id"`
	DocumentNumber string         `json:"document_number"`
	TableNumber    FlexibleString `json:"table_number"`
	CustomerName   string         `json:"customer_name"`
	Customer       *OrderCustomer `json:"customer"`
	IsTraining     bool           `json:"is_training"`
	Items          []OrderItem    `json:"items"`
}

type RoutingZone struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	PrinterType string `json:"printer_type"`
	PrinterIP   string `json:"printer_ip"`
	PrinterPort *int   `json:"printer_port"`
}

type TicketItem struct {
	ID            string  `json:"id"`
	OrderItemID   string  `json:"order_item_id"`
	Quantity      float64 `json:"quantity"`
	ActionType    string  `json:"action_type"`
	NotesSnapshot string  `json:"notes_snapshot"`
	ProductName   string  `json:"product_name"`
	VariantName   string  `json:"variant_name"`
}

type FulfillmentTicket struct {
	ID            string       `json:"id"`
	OrderID       string       `json:"order_id"`
	RoutingZoneID string       `json:"routing_zone_id"`
	TicketNumber  int          `json:"ticket_number"`
	IsAddition    bool         `json:"is_addition"`
	CreatedAt     string       `json:"created_at"`
	Items         []TicketItem `json:"items"`
	RoutingZone   *RoutingZone `json:"routing_zone"`
}

func formatQty(q float64) string {
	if q == float64(int64(q)) {
		return fmt.Sprintf("%d", int64(q))
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", q), "0"), ".")
}

func isDefaultVariant(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	return lower == "" || lower == "unico" || lower == "único" || lower == "default"
}

func orderDocLabel(o Order) string {
	if strings.TrimSpace(o.DocumentNumber) != "" {
		return o.DocumentNumber
	}
	if len(o.ID) > 8 {
		return o.ID[:8]
	}
	return o.ID
}

func orderCustomerLabel(o Order) string {
	if name := strings.TrimSpace(o.CustomerName); name != "" {
		return name
	}
	if o.Customer != nil {
		return strings.TrimSpace(o.Customer.FullName)
	}
	return ""
}

// BuildDifferentialComandaTicket renders a zone-specific ESC/POS comanda ticket.
func BuildDifferentialComandaTicket(order Order, ticket FulfillmentTicket, width int, workspaceName string, isAddition bool) []byte {
	b := NewEscPosBuilder(width)

	hasVoided := false
	for _, it := range ticket.Items {
		if it.ActionType == "VOIDED" {
			hasVoided = true
			break
		}
	}

	subTitleTag := ""
	if hasVoided {
		subTitleTag = "(ANULACION)"
	} else if isAddition {
		subTitleTag = "(ADICION)"
	}

	b.Align("center")

	if order.IsTraining {
		b.Bold(true).Size(1, 2).TextLine("*** MODO PRACTICA ***").Size(1, 1)
		b.TextLine("DOCUMENTO SIN VALOR FISCAL").Bold(false)
		b.Divider()
	}

	b.Bold(true).Size(2, 2).TextLine(fmt.Sprintf("COMANDA #%d", ticket.TicketNumber)).Size(1, 1).Bold(false)

	if subTitleTag != "" {
		b.Bold(true).Size(2, 2).TextLine(subTitleTag).Size(1, 1).Bold(false)
	}
	if strings.TrimSpace(workspaceName) != "" {
		b.TextLine(workspaceName)
	}
	if ticket.RoutingZone != nil {
		zone := strings.TrimSpace(ticket.RoutingZone.Name)
		lower := strings.ToLower(zone)
		if zone != "" && lower != "estacion" && lower != "estación" {
			b.Bold(true).TextLine("ZONA: " + strings.ToUpper(zone)).Bold(false)
		}
	}

	b.Divider()
	b.Size(2, 2).Bold(true).TextLine("#" + orderDocLabel(order)).Size(1, 1).Bold(false)

	if tbl := strings.TrimSpace(string(order.TableNumber)); tbl != "" {
		b.TextLine("MESA: " + tbl)
	}
	if cust := orderCustomerLabel(order); cust != "" {
		b.TextLine("Cliente: " + cust)
	}

	b.Divider().Align("left")

	orderItemMap := make(map[string]OrderItem, len(order.Items))
	for _, oi := range order.Items {
		orderItemMap[oi.ID] = oi
	}

	for _, ti := range ticket.Items {
		oi, hasOI := orderItemMap[ti.OrderItemID]
		name := "Producto Desconocido"
		if strings.TrimSpace(ti.ProductName) != "" {
			if !isDefaultVariant(ti.VariantName) {
				name = ti.ProductName + " - " + ti.VariantName
			} else {
				name = ti.ProductName
			}
		} else if hasOI && strings.TrimSpace(oi.Variant.ProductName) != "" {
			if !isDefaultVariant(oi.Variant.Name) {
				name = oi.Variant.ProductName + " - " + oi.Variant.Name
			} else {
				name = oi.Variant.ProductName
			}
		}

		qtyStr := formatQty(ti.Quantity)
		if ti.ActionType == "VOIDED" {
			b.Invert(true)
			b.TextLine(fmt.Sprintf("[ANULADO] - %sx", qtyStr))
			b.TextLine(name)
			b.Invert(false)
		} else {
			prefix := ""
			if isAddition {
				prefix = "[NUEVO] "
			}
			b.Bold(true).TextLine(fmt.Sprintf("%s%sx %s", prefix, qtyStr, name)).Bold(false)
			if hasOI {
				if strings.TrimSpace(oi.LotNumberSnapshot) != "" {
					b.TextLine("  [LOTE #" + oi.LotNumberSnapshot + "]")
				}
				for _, mod := range oi.Modifiers {
					b.TextLine("  > " + mod.OptionNameSnapshot)
				}
			}
			if strings.TrimSpace(ti.NotesSnapshot) != "" {
				b.TextLine("  Nota: " + ti.NotesSnapshot)
			}
		}
		b.Feed(1)
	}

	b.Divider().Align("center")
	b.Bold(true).TextLine("FIN DE COMANDA").Bold(false)

	if hasVoided {
		b.Beep(3, 2)
	}

	b.Feed(3).Cut()
	return b.Bytes()
}

// BuildFallbackComandaTicket renders a full-order comanda when no routing tickets exist.
func BuildFallbackComandaTicket(order Order, width int, workspaceName string) []byte {
	b := NewEscPosBuilder(width)
	b.Align("center")

	if order.IsTraining {
		b.Bold(true).Size(1, 2).TextLine("*** MODO PRACTICA ***").Size(1, 1)
		b.TextLine("DOCUMENTO SIN VALOR FISCAL").Bold(false)
		b.Divider()
	}

	b.Bold(true).Size(2, 2).TextLine("-- COMANDA --").Size(1, 1).Bold(false)
	if strings.TrimSpace(workspaceName) != "" {
		b.TextLine(workspaceName)
	}
	b.Divider()

	b.Size(2, 2).Bold(true).TextLine("#" + orderDocLabel(order))
	if tbl := strings.TrimSpace(string(order.TableNumber)); tbl != "" {
		b.TextLine("MESA: " + tbl)
	}
	b.Size(1, 1).Bold(false)

	if cust := orderCustomerLabel(order); cust != "" {
		b.TextLine("Cliente: " + cust)
	}

	b.Divider().Align("left")

	for _, item := range order.Items {
		name := item.Variant.ProductName
		if !isDefaultVariant(item.Variant.Name) {
			name += " - " + item.Variant.Name
		}
		b.Bold(true).TextLine(fmt.Sprintf("%sx %s", formatQty(item.Quantity), name)).Bold(false)
		if strings.TrimSpace(item.LotNumberSnapshot) != "" {
			b.TextLine("  [LOTE #" + item.LotNumberSnapshot + "]")
		}
		for _, mod := range item.Modifiers {
			b.TextLine("  > " + mod.OptionNameSnapshot)
		}
		if strings.TrimSpace(item.Notes) != "" {
			b.TextLine("  Nota: " + item.Notes)
		}
		b.Feed(1)
	}

	b.Divider().Align("center")
	b.Bold(true).TextLine("FIN DE COMANDA").Bold(false)
	b.Feed(3).Cut()
	return b.Bytes()
}
