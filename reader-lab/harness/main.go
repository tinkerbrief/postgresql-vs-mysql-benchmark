// Command art015-dbbench runs the same deterministic application-shaped workload
// through database/sql against PostgreSQL and MySQL. It never prints DSNs.
package main

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	defaultCustomers    = int64(10_000)
	defaultProducts     = int64(10_000)
	defaultOrders       = int64(200_000)
	itemsPerOrder       = int64(3)
	datasetSeed         = int64(15_015)
	baseInventory       = int64(1_000_000_000)
	benchmarkDBName     = "art015_lab"
	writeIDBase         = int64(1_000_000_000_000)
	writeIDRunStride    = int64(1_000_000_000)
	writeIDWorkerStride = int64(25_000_000)
	maxWriteSeq         = int64(25_000_000)
	harnessVersion      = "0.1.0"
)

type Engine string

const (
	Postgres Engine = "postgres"
	MySQL    Engine = "mysql"
)

type tableSpec struct {
	Name   string `json:"name"`
	Count  int64  `json:"count"`
	SHA256 string `json:"sha256"`
}

type Snapshot struct {
	HarnessVersion string            `json:"harness_version"`
	GoVersion      string            `json:"go_version"`
	Drivers        map[string]string `json:"drivers"`
	CapturedAtUTC  string            `json:"captured_at_utc"`
	Engine         Engine            `json:"engine"`
	Database       string            `json:"database"`
	ServerVersion  string            `json:"server_version"`
	Isolation      string            `json:"session_isolation"`
	Settings       map[string]string `json:"settings"`
}

type Counts struct {
	Started            int64 `json:"started"`
	SuccessInWindow    int64 `json:"successful_in_window"`
	LateSuccess        int64 `json:"late_success"`
	Failed             int64 `json:"failed"`
	LateFailed         int64 `json:"late_failed"`
	TimedOutOrCanceled int64 `json:"timed_out_or_canceled"`
	LatencySamples     int64 `json:"latency_samples"`
}

type LatencySummary struct {
	P50MS float64 `json:"p50_ms"`
	P95MS float64 `json:"p95_ms"`
	P99MS float64 `json:"p99_ms"`
	MinMS float64 `json:"min_ms"`
	MaxMS float64 `json:"max_ms"`
}

type ClassSummary struct {
	Counts     Counts         `json:"counts"`
	Latency    LatencySummary `json:"successful_in_window_latency_ms"`
	Throughput float64        `json:"successful_ops_per_sec"`
}

type WriteIntegrity struct {
	ExpectedCommittedOrders int64 `json:"expected_committed_orders"`
	ObservedOrders          int64 `json:"observed_orders"`
	ObservedItems           int64 `json:"observed_items"`
	MalformedOrders         int64 `json:"malformed_orders"`
	InventoryMismatches     int64 `json:"inventory_mismatches"`
	Passed                  bool  `json:"passed"`
}

type Event struct {
	Class         string
	Worker        int
	Sequence      int64
	StartOffsetNS int64
	EndOffsetNS   int64
	LatencyNS     int64
	Outcome       string
	ErrorClass    string
	Error         string
}

type workerStats struct {
	mu          sync.Mutex
	classes     map[string]*classStats
	events      []Event
	interrupted bool
}

type classStats struct {
	counts    Counts
	latencies []int64
}

type benchSummary struct {
	HarnessVersion      string                  `json:"harness_version"`
	Engine              Engine                  `json:"engine"`
	ServerVersion       string                  `json:"server_version"`
	RunID               int64                   `json:"run_id"`
	Repetition          int                     `json:"repetition"`
	Workload            string                  `json:"workload"`
	Seed                uint64                  `json:"seed"`
	Concurrency         int                     `json:"concurrency"`
	Isolation           string                  `json:"isolation"`
	WarmupSeconds       int                     `json:"warmup_seconds"`
	Warmup              map[string]Counts       `json:"warmup_counts"`
	ConfiguredSeconds   int                     `json:"configured_measurement_seconds"`
	ActualWindowSeconds float64                 `json:"actual_measurement_window_seconds"`
	ShutdownWaitMS      float64                 `json:"shutdown_wait_ms"`
	ShutdownBounded     bool                    `json:"shutdown_bounded"`
	Interrupted         bool                    `json:"interrupted"`
	StartedAtUTC        string                  `json:"started_at_utc"`
	StoppedAtUTC        string                  `json:"stopped_at_utc"`
	Status              string                  `json:"status"`
	Classes             map[string]ClassSummary `json:"classes"`
	Total               ClassSummary            `json:"total"`
	WriteIntegrity      WriteIntegrity          `json:"write_integrity"`
	RawEventsGzip       string                  `json:"raw_events_gzip"`
	Error               string                  `json:"error,omitempty"`
	rawEvents           []Event
}

type options struct {
	engine           Engine
	dsn              string
	database         *sql.DB
	openTimeout      time.Duration
	operationTimeout time.Duration
}

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.LUTC | log.Lmicroseconds)
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "init":
		err = runSimpleCommand("init", os.Args[2:])
	case "seed":
		err = runSimpleCommand("seed", os.Args[2:])
	case "verify":
		err = runSimpleCommand("verify", os.Args[2:])
	case "check":
		err = runSimpleCommand("check", os.Args[2:])
	case "reset":
		err = runSimpleCommand("reset", os.Args[2:])
	case "config":
		err = runConfig(os.Args[2:])
	case "explain":
		err = runExplain(os.Args[2:])
	case "bench":
		err = runBench(os.Args[2:])
	default:
		usage()
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		log.Printf("ERROR: %v", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `Usage: art015-dbbench <init|seed|verify|check|reset|config|explain|bench> [flags]

Required environment variables:
  PG_DSN      PostgreSQL DSN for database art015_lab
  MYSQL_DSN   MySQL DSN for database art015_lab

The program validates the database name and never logs a DSN. See ../README.md.`)
}

func parseEngine(value string) (Engine, error) {
	e := Engine(strings.ToLower(value))
	if e != Postgres && e != MySQL {
		return "", fmt.Errorf("engine must be postgres or mysql")
	}
	return e, nil
}

func envDSN(e Engine) (string, error) {
	name := "PG_DSN"
	if e == MySQL {
		name = "MYSQL_DSN"
	}
	dsn := os.Getenv(name)
	if strings.TrimSpace(dsn) == "" {
		return "", fmt.Errorf("required environment variable %s is empty", name)
	}
	return dsn, nil
}

func openDatabase(ctx context.Context, e Engine) (*sql.DB, error) {
	dsn, err := envDSN(e)
	if err != nil {
		return nil, err
	}
	driver := string(e)
	if e == Postgres {
		driver = "pgx"
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, fmt.Errorf("open database driver: %w", err)
	}
	db.SetMaxOpenConns(64)
	db.SetMaxIdleConns(64)
	db.SetConnMaxLifetime(0)
	pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := db.PingContext(pctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("database ping failed (DSN not shown): %w", err)
	}
	name, _, err := identity(pctx, db, e)
	if err != nil {
		db.Close()
		return nil, err
	}
	if name != benchmarkDBName {
		db.Close()
		return nil, fmt.Errorf("refusing database %q; expected dedicated database %q", name, benchmarkDBName)
	}
	return db, nil
}

func identity(ctx context.Context, db *sql.DB, e Engine) (database, version string, err error) {
	query := "SELECT current_database(), version()"
	if e == MySQL {
		query = "SELECT DATABASE(), VERSION()"
	}
	err = db.QueryRowContext(ctx, query).Scan(&database, &version)
	if err != nil {
		err = fmt.Errorf("read server identity: %w", err)
	}
	return
}

func runSimpleCommand(command string, args []string) error {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	engineName := fs.String("engine", "", "postgres or mysql")
	if err := fs.Parse(args); err != nil {
		return err
	}
	e, err := parseEngine(*engineName)
	if err != nil {
		return err
	}
	ctx := context.Background()
	db, err := openDatabase(ctx, e)
	if err != nil {
		return err
	}
	defer db.Close()
	switch command {
	case "init":
		return installSchema(ctx, db, e)
	case "seed":
		return seed(ctx, db, e)
	case "verify":
		return verifyBaseline(ctx, db, e, os.Stdout)
	case "check":
		return functionalCheck(ctx, db, e, os.Stdout)
	case "reset":
		return resetWrites(ctx, db, e, os.Stdout)
	default:
		return fmt.Errorf("unsupported simple command %q", command)
	}
}

func bind(e Engine, n int) string {
	if e == Postgres {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

func schemaStatements(e Engine) []string {
	if e == Postgres {
		return append([]string{
			`CREATE TABLE customers (id BIGINT PRIMARY KEY, email VARCHAR(120) COLLATE "C" NOT NULL UNIQUE, segment SMALLINT NOT NULL)`,
			`CREATE TABLE products (id BIGINT PRIMARY KEY, sku VARCHAR(32) COLLATE "C" NOT NULL UNIQUE, price_cents BIGINT NOT NULL CHECK (price_cents > 0))`,
			`CREATE TABLE inventory (product_id BIGINT PRIMARY KEY REFERENCES products(id), quantity BIGINT NOT NULL CHECK (quantity >= 0))`,
			`CREATE TABLE orders (id BIGINT PRIMARY KEY, customer_id BIGINT NOT NULL REFERENCES customers(id), created_at_epoch BIGINT NOT NULL, status SMALLINT NOT NULL, total_cents BIGINT NOT NULL CHECK (total_cents >= 0))`,
			`CREATE INDEX idx_orders_customer_created ON orders(customer_id, created_at_epoch, id)`,
			`CREATE TABLE order_items (order_id BIGINT NOT NULL REFERENCES orders(id), line_no SMALLINT NOT NULL, product_id BIGINT NOT NULL REFERENCES products(id), quantity SMALLINT NOT NULL CHECK (quantity > 0), unit_price_cents BIGINT NOT NULL CHECK (unit_price_cents > 0), line_total_cents BIGINT NOT NULL CHECK (line_total_cents > 0), PRIMARY KEY (order_id, line_no))`,
			`CREATE INDEX idx_order_items_product ON order_items(product_id)`,
		}, scratchSchemaStatements(e)...)
	}
	return append([]string{
		`CREATE TABLE customers (id BIGINT PRIMARY KEY, email VARCHAR(120) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_bin NOT NULL UNIQUE, segment SMALLINT NOT NULL) ENGINE=InnoDB`,
		`CREATE TABLE products (id BIGINT PRIMARY KEY, sku VARCHAR(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_bin NOT NULL UNIQUE, price_cents BIGINT NOT NULL, CHECK (price_cents > 0)) ENGINE=InnoDB`,
		`CREATE TABLE inventory (product_id BIGINT PRIMARY KEY, quantity BIGINT NOT NULL, CHECK (quantity >= 0), CONSTRAINT fk_inventory_product FOREIGN KEY (product_id) REFERENCES products(id)) ENGINE=InnoDB`,
		`CREATE TABLE orders (id BIGINT PRIMARY KEY, customer_id BIGINT NOT NULL, created_at_epoch BIGINT NOT NULL, status SMALLINT NOT NULL, total_cents BIGINT NOT NULL, CHECK (total_cents >= 0), CONSTRAINT fk_orders_customer FOREIGN KEY (customer_id) REFERENCES customers(id), KEY idx_orders_customer_created(customer_id, created_at_epoch, id)) ENGINE=InnoDB`,
		`CREATE TABLE order_items (order_id BIGINT NOT NULL, line_no SMALLINT NOT NULL, product_id BIGINT NOT NULL, quantity SMALLINT NOT NULL, unit_price_cents BIGINT NOT NULL, line_total_cents BIGINT NOT NULL, CHECK (quantity > 0), CHECK (unit_price_cents > 0), CHECK (line_total_cents > 0), PRIMARY KEY (order_id, line_no), KEY idx_order_items_product(product_id), CONSTRAINT fk_order_items_order FOREIGN KEY (order_id) REFERENCES orders(id), CONSTRAINT fk_order_items_product FOREIGN KEY (product_id) REFERENCES products(id)) ENGINE=InnoDB`,
	}, scratchSchemaStatements(e)...)
}

func scratchSchemaStatements(e Engine) []string {
	if e == Postgres {
		return []string{
			`CREATE TABLE bench_orders (id BIGINT PRIMARY KEY, customer_id BIGINT NOT NULL REFERENCES customers(id), created_at_epoch BIGINT NOT NULL, status SMALLINT NOT NULL, total_cents BIGINT NOT NULL CHECK (total_cents >= 0))`,
			`CREATE INDEX idx_bench_orders_customer_created ON bench_orders(customer_id, created_at_epoch, id)`,
			`CREATE TABLE bench_order_items (order_id BIGINT NOT NULL REFERENCES bench_orders(id), line_no SMALLINT NOT NULL, product_id BIGINT NOT NULL REFERENCES products(id), quantity SMALLINT NOT NULL CHECK (quantity > 0), unit_price_cents BIGINT NOT NULL CHECK (unit_price_cents > 0), line_total_cents BIGINT NOT NULL CHECK (line_total_cents > 0), PRIMARY KEY (order_id, line_no))`,
			`CREATE INDEX idx_bench_order_items_product ON bench_order_items(product_id)`,
		}
	}
	return []string{
		`CREATE TABLE bench_orders (id BIGINT PRIMARY KEY, customer_id BIGINT NOT NULL, created_at_epoch BIGINT NOT NULL, status SMALLINT NOT NULL, total_cents BIGINT NOT NULL, CHECK (total_cents >= 0), CONSTRAINT fk_bench_orders_customer FOREIGN KEY (customer_id) REFERENCES customers(id), KEY idx_bench_orders_customer_created(customer_id, created_at_epoch, id)) ENGINE=InnoDB`,
		`CREATE TABLE bench_order_items (order_id BIGINT NOT NULL, line_no SMALLINT NOT NULL, product_id BIGINT NOT NULL, quantity SMALLINT NOT NULL, unit_price_cents BIGINT NOT NULL, line_total_cents BIGINT NOT NULL, CHECK (quantity > 0), CHECK (unit_price_cents > 0), CHECK (line_total_cents > 0), PRIMARY KEY (order_id, line_no), KEY idx_bench_order_items_product(product_id), CONSTRAINT fk_bench_items_order FOREIGN KEY (order_id) REFERENCES bench_orders(id), CONSTRAINT fk_bench_items_product FOREIGN KEY (product_id) REFERENCES products(id)) ENGINE=InnoDB`,
	}
}

func installSchema(ctx context.Context, db *sql.DB, e Engine) error {
	var existing int
	q := `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = current_database() AND table_type = 'BASE TABLE'`
	if e == MySQL {
		q = `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE'`
	}
	if err := db.QueryRowContext(ctx, q).Scan(&existing); err != nil {
		return fmt.Errorf("check for existing tables: %w", err)
	}
	if existing != 0 {
		return fmt.Errorf("refusing to initialize non-empty %s database (%d existing tables); create a fresh isolated art015_lab database", e, existing)
	}
	for _, statement := range schemaStatements(e) {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("create schema statement failed: %w", err)
		}
	}
	log.Printf("schema installed on %s database=%s", e, benchmarkDBName)
	return nil
}

func priceCents(productID int64) int64   { return 1000 + (productID*31)%50_000 }
func quantity(orderID, line int64) int64 { return 1 + (orderID*7+line*13+datasetSeed)%5 }
func customerID(orderID int64) int64     { return (orderID-1+datasetSeed)%defaultCustomers + 1 }
func seededProductID(orderID, line int64) int64 {
	return (orderID*17+line*31+datasetSeed)%defaultProducts + 1
}
func expectedOrderTotal(orderID int64) int64 {
	var total int64
	for line := int64(0); line < itemsPerOrder; line++ {
		p := seededProductID(orderID, line)
		total += priceCents(p) * quantity(orderID, line)
	}
	return total
}

func insertSQL(e Engine, table string, cols int, rows int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "INSERT INTO %s VALUES ", table)
	arg := 1
	for r := 0; r < rows; r++ {
		if r > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('(')
		for c := 0; c < cols; c++ {
			if c > 0 {
				b.WriteByte(',')
			}
			b.WriteString(bind(e, arg))
			arg++
		}
		b.WriteByte(')')
	}
	return b.String()
}

func execBatch(ctx context.Context, db *sql.DB, e Engine, query string, values []any) error {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, query, values...); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func seed(ctx context.Context, db *sql.DB, e Engine) error {
	for _, table := range []string{"customers", "products", "inventory", "orders", "order_items"} {
		var n int64
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
			return fmt.Errorf("inspect %s before seed: %w", table, err)
		}
		if n != 0 {
			return fmt.Errorf("refusing to seed: %s already contains %d rows", table, n)
		}
	}
	log.Printf("seed start engine=%s customers=%d products=%d orders=%d items=%d", e, defaultCustomers, defaultProducts, defaultOrders, defaultOrders*itemsPerOrder)
	for start := int64(1); start <= defaultCustomers; start += 500 {
		count := min64(500, defaultCustomers-start+1)
		values := make([]any, 0, count*3)
		for id := start; id < start+count; id++ {
			values = append(values, id, fmt.Sprintf("customer-%05d@example.test", id), int16(id%5))
		}
		if err := execBatch(ctx, db, e, insertSQL(e, "customers", 3, int(count)), values); err != nil {
			return fmt.Errorf("seed customers at %d: %w", start, err)
		}
	}
	for start := int64(1); start <= defaultProducts; start += 500 {
		count := min64(500, defaultProducts-start+1)
		values := make([]any, 0, count*3)
		for id := start; id < start+count; id++ {
			values = append(values, id, fmt.Sprintf("SKU%08d", id), priceCents(id))
		}
		if err := execBatch(ctx, db, e, insertSQL(e, "products", 3, int(count)), values); err != nil {
			return fmt.Errorf("seed products at %d: %w", start, err)
		}
		inv := make([]any, 0, count*2)
		for id := start; id < start+count; id++ {
			inv = append(inv, id, baseInventory)
		}
		if err := execBatch(ctx, db, e, insertSQL(e, "inventory", 2, int(count)), inv); err != nil {
			return fmt.Errorf("seed inventory at %d: %w", start, err)
		}
	}
	for start := int64(1); start <= defaultOrders; start += 1000 {
		count := min64(1000, defaultOrders-start+1)
		orderValues := make([]any, 0, count*5)
		itemValues := make([]any, 0, count*itemsPerOrder*6)
		for id := start; id < start+count; id++ {
			orderValues = append(orderValues, id, customerID(id), int64(1_700_000_000)+(id+datasetSeed)%31_536_000, int16(1+id%3), expectedOrderTotal(id))
			for line := int64(0); line < itemsPerOrder; line++ {
				pid, qty := seededProductID(id, line), quantity(id, line)
				price := priceCents(pid)
				itemValues = append(itemValues, id, int16(line+1), pid, int16(qty), price, price*qty)
			}
		}
		if err := execBatch(ctx, db, e, insertSQL(e, "orders", 5, int(count)), orderValues); err != nil {
			return fmt.Errorf("seed orders at %d: %w", start, err)
		}
		if err := execBatch(ctx, db, e, insertSQL(e, "order_items", 6, int(count*itemsPerOrder)), itemValues); err != nil {
			return fmt.Errorf("seed order items at %d: %w", start, err)
		}
		if (start-1)%20_000 == 0 {
			log.Printf("seed progress orders=%d/%d", min64(start+count-1, defaultOrders), defaultOrders)
		}
	}
	return verifyBaseline(ctx, db, e, os.Stdout)
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func queryCount(ctx context.Context, db *sql.DB, table string) (int64, error) {
	var n int64
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n)
	return n, err
}

var fingerprintQueries = []struct{ table, query string }{
	{"customers", `SELECT id, email, segment FROM customers ORDER BY id`},
	{"products", `SELECT id, sku, price_cents FROM products ORDER BY id`},
	{"inventory", `SELECT product_id, quantity FROM inventory ORDER BY product_id`},
	{"orders", `SELECT id, customer_id, created_at_epoch, status, total_cents FROM orders ORDER BY id`},
	{"order_items", `SELECT order_id, line_no, product_id, quantity, unit_price_cents, line_total_cents FROM order_items ORDER BY order_id, line_no`},
}

func fingerprint(ctx context.Context, db *sql.DB, table, query string) (tableSpec, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return tableSpec{}, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return tableSpec{}, err
	}
	h := sha256.New()
	count := int64(0)
	for rows.Next() {
		values := make([]any, len(cols))
		dest := make([]any, len(cols))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return tableSpec{}, err
		}
		for _, value := range values {
			var text string
			switch v := value.(type) {
			case []byte:
				text = string(v)
			case nil:
				text = "<NULL>"
			default:
				text = fmt.Sprint(v)
			}
			var length [8]byte
			n := uint64(len(text))
			for i := 0; i < 8; i++ {
				length[i] = byte(n >> (8 * i))
			}
			_, _ = h.Write(length[:])
			_, _ = io.WriteString(h, text)
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return tableSpec{}, err
	}
	return tableSpec{Name: table, Count: count, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

func verifyBaseline(ctx context.Context, db *sql.DB, e Engine, out io.Writer) error {
	expectedCounts := map[string]int64{
		"customers":   defaultCustomers,
		"products":    defaultProducts,
		"inventory":   defaultProducts,
		"orders":      defaultOrders,
		"order_items": defaultOrders * itemsPerOrder,
	}
	result := make(map[string]tableSpec, len(fingerprintQueries))
	for _, spec := range fingerprintQueries {
		got, err := fingerprint(ctx, db, spec.table, spec.query)
		if err != nil {
			return fmt.Errorf("fingerprint %s: %w", spec.table, err)
		}
		if got.Count != expectedCounts[spec.table] {
			return fmt.Errorf("%s row count %d does not match expected %d", spec.table, got.Count, expectedCounts[spec.table])
		}
		result[spec.table] = got
	}
	var badInventory int64
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM inventory WHERE quantity <> "+bind(e, 1), baseInventory).Scan(&badInventory); err != nil {
		return fmt.Errorf("verify baseline inventory: %w", err)
	}
	if badInventory != 0 {
		return fmt.Errorf("baseline inventory has %d rows with unexpected quantity", badInventory)
	}
	var badItemGroups int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT order_id FROM order_items GROUP BY order_id HAVING COUNT(*) <> 3) AS bad`).Scan(&badItemGroups); err != nil {
		return fmt.Errorf("verify items per order: %w", err)
	}
	if badItemGroups != 0 {
		return fmt.Errorf("found %d seeded orders without exactly 3 line items", badItemGroups)
	}
	encoded, err := json.MarshalIndent(map[string]any{"engine": e, "database": benchmarkDBName, "verified_at_utc": time.Now().UTC().Format(time.RFC3339Nano), "dataset": map[string]any{"seed": datasetSeed, "generator_version": "art015-fixed-formula-v1", "customers": defaultCustomers, "products": defaultProducts, "orders": defaultOrders, "order_items": defaultOrders * itemsPerOrder, "inventory_quantity_each": baseInventory}, "tables": result}, "", "  ")
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out, string(encoded)); err != nil {
		return err
	}
	return nil
}

func resetWrites(ctx context.Context, db *sql.DB, e Engine, out io.Writer) error {
	// Rebuild the two scratch tables so each run starts with fresh empty indexes.
	// MySQL cannot TRUNCATE an InnoDB parent table while a child FK references it.
	statements := []string{"DROP TABLE bench_order_items", "DROP TABLE bench_orders"}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("drop scratch write table: %w", err)
		}
	}
	for _, statement := range scratchSchemaStatements(e) {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("recreate scratch write schema: %w", err)
		}
	}
	if _, err := db.ExecContext(ctx, "UPDATE inventory SET quantity = "+bind(e, 1), baseInventory); err != nil {
		return fmt.Errorf("restore inventory baseline: %w", err)
	}
	var writeOrders, writeItems, badInventory int64
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM bench_orders").Scan(&writeOrders); err != nil {
		return err
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM bench_order_items").Scan(&writeItems); err != nil {
		return err
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM inventory WHERE quantity <> "+bind(e, 1), baseInventory).Scan(&badInventory); err != nil {
		return err
	}
	if writeOrders != 0 || writeItems != 0 || badInventory != 0 {
		return fmt.Errorf("reset verification failed: bench_orders=%d bench_order_items=%d nonbaseline_inventory=%d", writeOrders, writeItems, badInventory)
	}
	_, err := fmt.Fprintf(out, "reset PASS engine=%s write_orders=%d write_items=%d inventory_nonbaseline=%d\n", e, writeOrders, writeItems, badInventory)
	return err
}

func functionalCheck(ctx context.Context, db *sql.DB, e Engine, out io.Writer) error {
	if err := verifyBaseline(ctx, db, e, io.Discard); err != nil {
		return fmt.Errorf("functional check baseline gate: %w", err)
	}
	if err := resetWrites(ctx, db, e, io.Discard); err != nil {
		return err
	}
	var before int64
	if err := db.QueryRowContext(ctx, "SELECT quantity FROM inventory WHERE product_id = 1").Scan(&before); err != nil {
		return err
	}
	id := writeIDBase + 999_999_999
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE inventory SET quantity = quantity - 1 WHERE product_id = 1"); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO bench_orders VALUES ("+bind(e, 1)+","+bind(e, 2)+","+bind(e, 3)+",1,"+bind(e, 4)+")", id, int64(1), int64(1_800_000_000), priceCents(1)); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO bench_order_items VALUES ("+bind(e, 1)+","+bind(e, 2)+","+bind(e, 3)+","+bind(e, 4)+","+bind(e, 5)+","+bind(e, 6)+")", id, int64(1), int64(1), int64(1), priceCents(1), priceCents(1)); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Rollback(); err != nil {
		return fmt.Errorf("rollback check: %w", err)
	}
	var after, orders, items int64
	if err := db.QueryRowContext(ctx, "SELECT quantity FROM inventory WHERE product_id = 1").Scan(&after); err != nil {
		return err
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM bench_orders WHERE id = "+bind(e, 1), id).Scan(&orders); err != nil {
		return err
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM bench_order_items WHERE order_id = "+bind(e, 1), id).Scan(&items); err != nil {
		return err
	}
	if before != after || orders != 0 || items != 0 {
		return fmt.Errorf("rollback parity failed: inventory %d->%d, order rows=%d, item rows=%d", before, after, orders, items)
	}
	_, err = fmt.Fprintf(out, "functional rollback PASS engine=%s inventory=%d orders=%d items=%d\n", e, after, orders, items)
	return err
}

func verifyRunWrites(ctx context.Context, db *sql.DB, expected int64) (WriteIntegrity, error) {
	check := WriteIntegrity{ExpectedCommittedOrders: expected}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bench_orders`).Scan(&check.ObservedOrders); err != nil {
		return check, err
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bench_order_items`).Scan(&check.ObservedItems); err != nil {
		return check, err
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bench_orders o LEFT JOIN (SELECT order_id, COUNT(*) AS n, SUM(line_total_cents) AS total FROM bench_order_items GROUP BY order_id) i ON i.order_id = o.id WHERE COALESCE(i.n, 0) <> 3 OR COALESCE(i.total, 0) <> o.total_cents`).Scan(&check.MalformedOrders); err != nil {
		return check, err
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM inventory i LEFT JOIN (SELECT product_id, SUM(quantity) AS sold FROM bench_order_items GROUP BY product_id) x ON x.product_id = i.product_id WHERE i.quantity <> 1000000000 - COALESCE(x.sold, 0)`).Scan(&check.InventoryMismatches); err != nil {
		return check, err
	}
	check.Passed = check.ExpectedCommittedOrders == check.ObservedOrders && check.ObservedItems == check.ObservedOrders*itemsPerOrder && check.MalformedOrders == 0 && check.InventoryMismatches == 0
	return check, nil
}

func captureSnapshot(ctx context.Context, db *sql.DB, e Engine) (Snapshot, error) {
	name, version, err := identity(ctx, db, e)
	if err != nil {
		return Snapshot{}, err
	}
	s := Snapshot{HarnessVersion: harnessVersion, GoVersion: runtime.Version(), Drivers: driverVersions(), CapturedAtUTC: time.Now().UTC().Format(time.RFC3339Nano), Engine: e, Database: name, ServerVersion: version, Settings: map[string]string{}}
	if e == Postgres {
		for _, setting := range []string{"default_transaction_isolation", "fsync", "synchronous_commit", "full_page_writes", "max_connections", "shared_buffers", "work_mem", "effective_cache_size", "wal_level", "wal_sync_method", "max_wal_size", "checkpoint_timeout", "checkpoint_completion_target", "archive_mode", "autovacuum", "autovacuum_max_workers", "autovacuum_naptime", "random_page_cost", "effective_io_concurrency"} {
			var value string
			if err := db.QueryRowContext(ctx, "SHOW "+setting).Scan(&value); err != nil {
				return Snapshot{}, fmt.Errorf("read PostgreSQL setting %s: %w", setting, err)
			}
			s.Settings[setting] = value
			if setting == "default_transaction_isolation" {
				s.Isolation = value
			}
		}
	} else {
		rows, err := db.QueryContext(ctx, `SHOW VARIABLES WHERE Variable_name IN ('transaction_isolation','innodb_flush_log_at_trx_commit','sync_binlog','log_bin','innodb_doublewrite','container_aware','innodb_numa_interleave','max_connections','innodb_buffer_pool_size','innodb_flush_method','version_comment','innodb_adaptive_hash_index','innodb_autoinc_lock_mode','innodb_io_capacity','innodb_log_buffer_size','innodb_redo_log_capacity','innodb_page_size','innodb_stats_persistent','innodb_flush_log_at_timeout','innodb_flush_sync','performance_schema')`)
		if err != nil {
			return Snapshot{}, fmt.Errorf("read MySQL settings: %w", err)
		}
		for rows.Next() {
			var key, value string
			if err := rows.Scan(&key, &value); err != nil {
				rows.Close()
				return Snapshot{}, err
			}
			s.Settings[key] = value
			if key == "transaction_isolation" {
				s.Isolation = value
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return Snapshot{}, err
		}
		rows.Close()
	}
	return s, nil
}

func driverVersions() map[string]string {
	versions := map[string]string{"github.com/go-sql-driver/mysql": "v1.10.2", "github.com/jackc/pgx/v5": "v5.13.0"}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if _, wanted := versions[dep.Path]; wanted {
				versions[dep.Path] = dep.Version
			}
		}
	}
	return versions
}

func saveJSON(path string, value any) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func runConfig(args []string) error {
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	engineName := fs.String("engine", "", "postgres or mysql")
	out := fs.String("out", "", "optional JSON output path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	e, err := parseEngine(*engineName)
	if err != nil {
		return err
	}
	db, err := openDatabase(context.Background(), e)
	if err != nil {
		return err
	}
	defer db.Close()
	s, err := captureSnapshot(context.Background(), db, e)
	if err != nil {
		return err
	}
	if err := enforceBenchmarkSettings(s); err != nil {
		return err
	}
	if *out != "" {
		if err := saveJSON(*out, s); err != nil {
			return err
		}
	}
	encoded, _ := json.MarshalIndent(s, "", "  ")
	_, err = fmt.Fprintln(os.Stdout, string(encoded))
	return err
}

func enforceBenchmarkSettings(s Snapshot) error {
	isolation := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s.Isolation), "-", " "))
	if isolation != "READ COMMITTED" {
		return fmt.Errorf("requires READ COMMITTED session isolation; observed %q", s.Isolation)
	}
	if s.Engine == Postgres {
		for key, expected := range map[string]string{"fsync": "on", "synchronous_commit": "on", "full_page_writes": "on"} {
			if strings.ToLower(s.Settings[key]) != expected {
				return fmt.Errorf("requires PostgreSQL %s=%s, observed %q", key, expected, s.Settings[key])
			}
		}
	} else {
		if !strings.EqualFold(s.Settings["container_aware"], "ON") {
			return fmt.Errorf("requires MySQL container_aware=ON so server tuning honors the 2 GiB memory and CPU-set limits, observed %q", s.Settings["container_aware"])
		}
		if !strings.EqualFold(s.Settings["innodb_numa_interleave"], "OFF") {
			return fmt.Errorf("requires MySQL innodb_numa_interleave=OFF because this container cannot apply the host NUMA memory policy, observed %q", s.Settings["innodb_numa_interleave"])
		}
		if s.Settings["innodb_flush_log_at_trx_commit"] != "1" {
			return fmt.Errorf("requires MySQL innodb_flush_log_at_trx_commit=1, observed %q", s.Settings["innodb_flush_log_at_trx_commit"])
		}
		if !strings.EqualFold(s.Settings["innodb_doublewrite"], "ON") {
			return fmt.Errorf("requires MySQL innodb_doublewrite=ON, observed %q", s.Settings["innodb_doublewrite"])
		}
		if strings.EqualFold(s.Settings["log_bin"], "ON") && s.Settings["sync_binlog"] != "1" {
			return fmt.Errorf("binary logging is enabled but sync_binlog is not 1 (observed %q)", s.Settings["sync_binlog"])
		}
	}
	return nil
}

func runExplain(args []string) error {
	fs := flag.NewFlagSet("explain", flag.ContinueOnError)
	engineName := fs.String("engine", "", "postgres or mysql")
	out := fs.String("out", "", "write raw plan to file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	e, err := parseEngine(*engineName)
	if err != nil {
		return err
	}
	db, err := openDatabase(context.Background(), e)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.ExecContext(context.Background(), sessionIsolationSQL(e)); err != nil {
		return fmt.Errorf("set explain isolation: %w", err)
	}
	queries := []struct{ name, sql string }{
		{"indexed_product_point_read", `SELECT id, sku, price_cents FROM products WHERE id = 5000`},
		{"customer_order_join_aggregation", `SELECT COUNT(DISTINCT o.id), COALESCE(SUM(oi.line_total_cents), 0) FROM orders o JOIN order_items oi ON oi.order_id = o.id WHERE o.id <= 200000 AND o.customer_id = 42 AND o.created_at_epoch >= 1700000000 AND o.created_at_epoch < 1731536000`},
	}
	var b strings.Builder
	for _, item := range queries {
		explain := "EXPLAIN ANALYZE " + item.sql
		if e == Postgres {
			explain = "EXPLAIN (ANALYZE, BUFFERS, FORMAT TEXT) " + item.sql
		}
		rows, err := db.QueryContext(context.Background(), explain)
		if err != nil {
			return fmt.Errorf("explain %s: %w", item.name, err)
		}
		fmt.Fprintf(&b, "## %s\n", item.name)
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				rows.Close()
				return err
			}
			b.WriteString(line)
			b.WriteByte('\n')
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
	}
	if *out != "" {
		if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(*out, []byte(b.String()), 0o644); err != nil {
			return err
		}
	}
	_, err = io.WriteString(os.Stdout, b.String())
	return err
}

func sessionIsolationSQL(e Engine) string {
	if e == Postgres {
		return `SET SESSION CHARACTERISTICS AS TRANSACTION ISOLATION LEVEL READ COMMITTED`
	}
	return `SET SESSION TRANSACTION ISOLATION LEVEL READ COMMITTED`
}

func expectedCustomer(customer int64) (orderCount, totalCents int64) {
	first := ((customer-1-datasetSeed)%defaultCustomers+defaultCustomers)%defaultCustomers + 1
	for id := first; id <= defaultOrders; id += defaultCustomers {
		created := int64(1_700_000_000) + (id+datasetSeed)%31_536_000
		if created >= 1_700_000_000 && created < 1_731_536_000 {
			orderCount++
			totalCents += expectedOrderTotal(id)
		}
	}
	return
}

func writeID(runID int64, worker int, seq int64) (int64, error) {
	if runID < 0 || runID >= 1_000_000_000 {
		return 0, fmt.Errorf("run-id out of bounds")
	}
	if seq < 0 || seq >= maxWriteSeq {
		return 0, fmt.Errorf("worker write sequence exceeded reserved ID range")
	}
	return writeIDBase + runID*writeIDRunStride + int64(worker)*writeIDWorkerStride + seq, nil
}

type rng struct{ state uint64 }

func (r *rng) next() uint64 {
	r.state += 0x9e3779b97f4a7c15
	z := r.state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func classFor(workload string, random uint64) string {
	switch workload {
	case "point":
		return "point_read"
	case "join":
		return "join_aggregation"
	case "order":
		return "durable_order_transaction"
	case "mixed":
		if random%10 < 7 {
			return "point_read"
		}
		return "durable_order_transaction"
	default:
		return ""
	}
}

func writeProductIDs(seed uint64) []int64 {
	start := int64(seed % uint64(defaultProducts))
	pids := []int64{start + 1, (start+3333)%defaultProducts + 1, (start+6666)%defaultProducts + 1}
	sort.Slice(pids, func(i, j int) bool { return pids[i] < pids[j] })
	return pids
}

func doOperation(ctx context.Context, conn *sql.Conn, e Engine, class string, customer int64, product int64, orderID int64, seed uint64, seq int64, worker int) error {
	switch class {
	case "point_read":
		var id, price int64
		var sku string
		if err := conn.QueryRowContext(ctx, "SELECT id, sku, price_cents FROM products WHERE id = "+bind(e, 1), product).Scan(&id, &sku, &price); err != nil {
			return err
		}
		if id != product || sku != fmt.Sprintf("SKU%08d", product) || price != priceCents(product) {
			return fmt.Errorf("point-read result mismatch for product %d", product)
		}
		return nil
	case "join_aggregation":
		var count, total int64
		query := `SELECT COUNT(DISTINCT o.id), COALESCE(SUM(oi.line_total_cents), 0) FROM orders o JOIN order_items oi ON oi.order_id = o.id WHERE o.id <= 200000 AND o.customer_id = ` + bind(e, 1) + ` AND o.created_at_epoch >= 1700000000 AND o.created_at_epoch < 1731536000`
		if err := conn.QueryRowContext(ctx, query, customer).Scan(&count, &total); err != nil {
			return err
		}
		wantCount, wantTotal := expectedCustomer(customer)
		if count != wantCount || total != wantTotal {
			return fmt.Errorf("join result mismatch for customer %d: got (%d,%d), expected (%d,%d)", customer, count, total, wantCount, wantTotal)
		}
		return nil
	case "durable_order_transaction":
		if seq >= maxWriteSeq {
			return fmt.Errorf("worker %d reached maximum write sequence", worker)
		}
		id, err := writeID(orderID, worker, seq)
		if err != nil {
			return err
		}
		// Three distinct products, sorted to give all writers the same lock order.
		pids := writeProductIDs(seed)
		if pids[0] == pids[1] || pids[1] == pids[2] {
			return fmt.Errorf("generated duplicate inventory keys")
		}
		type line struct{ id, qty, price, total int64 }
		lines := make([]line, 3)
		var orderTotal int64
		for i, pid := range pids {
			qty := 1 + int64((seed+uint64(i)*23)%5)
			price := priceCents(pid)
			lines[i] = line{id: pid, qty: qty, price: price, total: qty * price}
			orderTotal += qty * price
		}
		tx, err := conn.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if err != nil {
			return err
		}
		committed := false
		defer func() {
			if !committed {
				_ = tx.Rollback()
			}
		}()
		for _, item := range lines {
			result, err := tx.ExecContext(ctx, "UPDATE inventory SET quantity = quantity - "+bind(e, 1)+" WHERE product_id = "+bind(e, 2)+" AND quantity >= "+bind(e, 3), item.qty, item.id, item.qty)
			if err != nil {
				return err
			}
			affected, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if affected != 1 {
				return fmt.Errorf("inventory invariant failed for product %d", item.id)
			}
		}
		createdAt := int64(1_800_000_000) + int64(seed%31_536_000)
		_, err = tx.ExecContext(ctx, "INSERT INTO bench_orders VALUES ("+bind(e, 1)+","+bind(e, 2)+","+bind(e, 3)+",1,"+bind(e, 4)+")", id, customer, createdAt, orderTotal)
		if err != nil {
			return err
		}
		for i, item := range lines {
			_, err = tx.ExecContext(ctx, "INSERT INTO bench_order_items VALUES ("+bind(e, 1)+","+bind(e, 2)+","+bind(e, 3)+","+bind(e, 4)+","+bind(e, 5)+","+bind(e, 6)+")", id, i+1, item.id, item.qty, item.price, item.total)
			if err != nil {
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		committed = true
		return nil
	default:
		return fmt.Errorf("unknown operation class %q", class)
	}
}

func errorClass(err error) (string, bool) {
	if err == nil {
		return "", false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "context_timeout_or_cancel", true
	}
	msg := strings.ToLower(err.Error())
	for _, term := range []string{"deadlock", "serialization", "lock wait timeout", "duplicate key", "constraint", "connection reset", "broken pipe", "connection refused"} {
		if strings.Contains(msg, term) {
			return strings.ReplaceAll(term, " ", "_"), false
		}
	}
	return "other", false
}

func runWarmup(ctx context.Context, db *sql.DB, e Engine, workload string, concurrency int, duration time.Duration, seed uint64, runID int64, opTimeout time.Duration) (*workerStats, error) {
	return runWorkers(ctx, db, e, workload, concurrency, duration, seed, runID, opTimeout, false, nil)
}

func runWorkers(ctx context.Context, db *sql.DB, e Engine, workload string, concurrency int, duration time.Duration, seed uint64, runID int64, opTimeout time.Duration, keepEvents bool, out *benchSummary) (*workerStats, error) {
	stats := &workerStats{classes: map[string]*classStats{}}
	conns := make([]*sql.Conn, 0, concurrency)
	for i := 0; i < concurrency; i++ {
		conn, err := db.Conn(ctx)
		if err != nil {
			for _, c := range conns {
				c.Close()
			}
			return nil, fmt.Errorf("acquire worker connection: %w", err)
		}
		if _, err := conn.ExecContext(ctx, sessionIsolationSQL(e)); err != nil {
			conn.Close()
			for _, c := range conns {
				c.Close()
			}
			return nil, fmt.Errorf("set worker isolation: %w", err)
		}
		conns = append(conns, conn)
	}
	defer func() {
		for _, c := range conns {
			_ = c.Close()
		}
	}()
	startCh := make(chan struct{})
	stopCh := make(chan struct{})
	var cutoffOffset atomic.Int64
	cutoffOffset.Store(-1)
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { close(stopCh) }) }
	var start, deadline time.Time
	var ready sync.WaitGroup
	ready.Add(concurrency)
	var wg sync.WaitGroup
	for worker := 0; worker < concurrency; worker++ {
		wg.Add(1)
		go func(worker int, conn *sql.Conn) {
			defer wg.Done()
			prng := rng{state: seed ^ (uint64(worker+1) * 0xd6e8feb86659fd93)}
			seq, writeSeq := int64(0), int64(0)
			ready.Done()
			<-startCh
			for {
				select {
				case <-stopCh:
					return
				default:
				}
				if !time.Now().Before(deadline) {
					return
				}
				seq++
				random := prng.next()
				class := classFor(workload, random)
				customer := int64(random%uint64(defaultCustomers)) + 1
				product := int64((random>>17)%uint64(defaultProducts)) + 1
				thisWrite := writeSeq
				if class == "durable_order_transaction" {
					thisWrite++
					writeSeq++
				}
				opSeed := prng.next() ^ uint64(seq)
				opCtx, cancel := context.WithTimeout(ctx, opTimeout)
				opStart := time.Now()
				startedOffset := opStart.Sub(start).Nanoseconds()
				err := doOperation(opCtx, conn, e, class, customer, product, runID, opSeed, thisWrite, worker)
				cancel()
				opEnd := time.Now()
				latency := opEnd.Sub(opStart).Nanoseconds()
				classErr, timed := errorClass(err)
				endOffset := opEnd.Sub(start).Nanoseconds()
				cutoff := cutoffOffset.Load()
				if cutoff < 0 {
					cutoff = duration.Nanoseconds()
				}
				inWindow := endOffset <= cutoff
				if err == nil && !inWindow {
					// An operation finishing after the fixed deadline is retained as a late completion.
				}
				stats.mu.Lock()
				cs := stats.classes[class]
				if cs == nil {
					cs = &classStats{}
					stats.classes[class] = cs
				}
				cs.counts.Started++
				outcome := "success"
				if err != nil {
					outcome = "failed"
					if timed {
						cs.counts.TimedOutOrCanceled++
					}
					if !inWindow {
						cs.counts.LateFailed++
					} else {
						cs.counts.Failed++
					}
				} else if !inWindow {
					outcome = "late_success"
					cs.counts.LateSuccess++
				} else {
					cs.counts.SuccessInWindow++
					if keepEvents {
						cs.latencies = append(cs.latencies, latency)
					}
				}
				if keepEvents {
					msg := ""
					if err != nil {
						msg = err.Error()
						if len(msg) > 300 {
							msg = msg[:300]
						}
					}
					stats.events = append(stats.events, Event{Class: class, Worker: worker, Sequence: seq, StartOffsetNS: startedOffset, EndOffsetNS: endOffset, LatencyNS: latency, Outcome: outcome, ErrorClass: classErr, Error: msg})
				}
				stats.mu.Unlock()
			}
		}(worker, conns[worker])
	}
	ready.Wait()
	start = time.Now()
	deadline = start.Add(duration)
	close(startCh)
	if out != nil {
		out.StartedAtUTC = start.UTC().Format(time.RFC3339Nano)
		log.Printf("measurement start engine=%s workload=%s concurrency=%d duration=%s", e, workload, concurrency, duration)
	}
	remaining := time.Until(deadline)
	if remaining < 0 {
		remaining = 0
	}
	timer := time.NewTimer(remaining)
	tick := time.NewTicker(10 * time.Second)
	signalCh := make(chan os.Signal, 1)
	signal.Notify(signalCh, os.Interrupt, syscall.SIGTERM)
	interrupted := false
	waiting := true
	for waiting {
		select {
		case <-timer.C:
			cutoffOffset.Store(duration.Nanoseconds())
			stop()
			waiting = false
		case sig := <-signalCh:
			interrupted = true
			cutoffOffset.Store(time.Since(start).Nanoseconds())
			log.Printf("received %s; stopping new operations", sig)
			stop()
			waiting = false
		case <-tick.C:
			log.Printf("measurement progress engine=%s workload=%s elapsed=%s", e, workload, time.Since(start).Round(time.Second))
		}
	}
	timer.Stop()
	tick.Stop()
	signal.Stop(signalCh)
	cutoff := cutoffOffset.Load()
	if cutoff < 0 {
		cutoff = duration.Nanoseconds()
	}
	stopAt := start.Add(time.Duration(cutoff))
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	shutdownBound := opTimeout + 5*time.Second
	select {
	case <-done:
	case <-time.After(shutdownBound):
		for _, c := range conns {
			_ = c.Close()
		}
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			return nil, fmt.Errorf("worker shutdown exceeded bound %s", shutdownBound)
		}
	}
	if out != nil {
		out.Interrupted = interrupted
		out.StoppedAtUTC = stopAt.UTC().Format(time.RFC3339Nano)
		out.ActualWindowSeconds = stopAt.Sub(start).Seconds()
		out.ShutdownWaitMS = time.Since(stopAt).Seconds() * 1000
		out.ShutdownBounded = out.ShutdownWaitMS <= shutdownBound.Seconds()*1000
	}
	stats.interrupted = interrupted
	combined := make(map[string]Counts)
	stats.mu.Lock()
	defer stats.mu.Unlock()
	for name, class := range stats.classes {
		class.counts.LatencySamples = int64(len(class.latencies))
		combined[name] = class.counts
	}
	if out != nil {
		out.Classes = make(map[string]ClassSummary, len(stats.classes))
		var total classStats
		for name, class := range stats.classes {
			lat := latencySummary(class.latencies)
			throughput := 0.0
			window := out.ActualWindowSeconds
			if window > 0 {
				throughput = float64(class.counts.SuccessInWindow) / window
			}
			out.Classes[name] = ClassSummary{Counts: class.counts, Latency: lat, Throughput: throughput}
			total.counts.Started += class.counts.Started
			total.counts.SuccessInWindow += class.counts.SuccessInWindow
			total.counts.LateSuccess += class.counts.LateSuccess
			total.counts.Failed += class.counts.Failed
			total.counts.LateFailed += class.counts.LateFailed
			total.counts.TimedOutOrCanceled += class.counts.TimedOutOrCanceled
			total.latencies = append(total.latencies, class.latencies...)
		}
		total.counts.LatencySamples = int64(len(total.latencies))
		for name, class := range stats.classes {
			class.counts.LatencySamples = int64(len(class.latencies))
			out.Classes[name] = ClassSummary{Counts: class.counts, Latency: latencySummary(class.latencies), Throughput: out.Classes[name].Throughput}
		}
		throughput := 0.0
		if out.ActualWindowSeconds > 0 {
			throughput = float64(total.counts.SuccessInWindow) / out.ActualWindowSeconds
		}
		out.Total = ClassSummary{Counts: total.counts, Latency: latencySummary(total.latencies), Throughput: throughput}
		if interrupted {
			out.Status = "interrupted"
		} else if !out.ShutdownBounded {
			out.Status = "shutdown_unbounded"
		} else if total.counts.Failed+total.counts.LateFailed > 0 {
			out.Status = "completed_with_errors"
		} else {
			out.Status = "completed"
		}
	}
	if out != nil {
		out.rawEvents = stats.events
	}
	return stats, nil
}

func latencySummary(values []int64) LatencySummary {
	if len(values) == 0 {
		return LatencySummary{}
	}
	ordered := append([]int64(nil), values...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })
	quantile := func(p float64) float64 {
		idx := int(math.Ceil(p*float64(len(ordered)))) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(ordered) {
			idx = len(ordered) - 1
		}
		return float64(ordered[idx]) / 1e6
	}
	return LatencySummary{P50MS: quantile(.50), P95MS: quantile(.95), P99MS: quantile(.99), MinMS: float64(ordered[0]) / 1e6, MaxMS: float64(ordered[len(ordered)-1]) / 1e6}
}

func writeEvents(path string, events []Event) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sort.Slice(events, func(i, j int) bool {
		if events[i].StartOffsetNS != events[j].StartOffsetNS {
			return events[i].StartOffsetNS < events[j].StartOffsetNS
		}
		if events[i].Worker != events[j].Worker {
			return events[i].Worker < events[j].Worker
		}
		return events[i].Sequence < events[j].Sequence
	})
	gz := gzip.NewWriter(f)
	buffered := bufio.NewWriterSize(gz, 1<<20)
	cw := csv.NewWriter(buffered)
	if err := cw.Write([]string{"class", "worker", "sequence", "start_offset_ns", "end_offset_ns", "latency_ns", "outcome", "error_class", "error"}); err != nil {
		return err
	}
	for _, e := range events {
		if err := cw.Write([]string{e.Class, strconv.Itoa(e.Worker), strconv.FormatInt(e.Sequence, 10), strconv.FormatInt(e.StartOffsetNS, 10), strconv.FormatInt(e.EndOffsetNS, 10), strconv.FormatInt(e.LatencyNS, 10), e.Outcome, e.ErrorClass, e.Error}); err != nil {
			return err
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return err
	}
	// Flush the wrapped CSV buffer before finalizing gzip.
	if err := buffered.Flush(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	return f.Close()
}

func runBench(args []string) error {
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	engineName := fs.String("engine", "", "postgres or mysql")
	workload := fs.String("workload", "", "point, join, order, or mixed")
	concurrency := fs.Int("concurrency", 1, "worker count")
	warmup := fs.Int("warmup-sec", 10, "discarded warmup seconds")
	duration := fs.Int("duration-sec", 20, "measured seconds")
	repetition := fs.Int("repetition", 1, "repetition number")
	runID := fs.Int64("run-id", 1, "unique run ID")
	seedValue := fs.Uint64("seed", 15015, "deterministic workload seed")
	opTimeoutSec := fs.Int("op-timeout-sec", 10, "per-operation timeout seconds")
	outDir := fs.String("out-dir", "results", "directory for summary and raw samples")
	if err := fs.Parse(args); err != nil {
		return err
	}
	e, err := parseEngine(*engineName)
	if err != nil {
		return err
	}
	if !map[string]bool{"point": true, "join": true, "order": true, "mixed": true}[*workload] {
		return fmt.Errorf("workload must be point, join, order, or mixed")
	}
	if *concurrency < 1 || *concurrency > 32 {
		return fmt.Errorf("concurrency must be between 1 and 32")
	}
	if *warmup < 0 || *warmup > 600 || *duration < 1 || *duration > 3600 {
		return fmt.Errorf("warmup or duration is out of range")
	}
	if *runID < 0 || *runID >= 1_000_000_000 || *runID+10_000_000 >= 1_000_000_000 {
		return fmt.Errorf("run-id out of range")
	}
	if *opTimeoutSec < 1 || *opTimeoutSec > 120 {
		return fmt.Errorf("op timeout must be 1-120 seconds")
	}
	if *warmup > 0 && *runID+1_000_000 >= 1_000_000_000 {
		return fmt.Errorf("run-id too large for warmup ID allocation")
	}
	ctx := context.Background()
	db, err := openDatabase(ctx, e)
	if err != nil {
		return err
	}
	defer db.Close()
	snapshot, err := captureSnapshot(ctx, db, e)
	if err != nil {
		return err
	}
	if err := enforceBenchmarkSettings(snapshot); err != nil {
		return err
	}
	if err := resetWrites(ctx, db, e, io.Discard); err != nil {
		return err
	}
	if err := verifyBaseline(ctx, db, e, io.Discard); err != nil {
		return fmt.Errorf("baseline gate failed: %w", err)
	}
	warmupCounts := map[string]Counts{}
	if *warmup > 0 {
		log.Printf("warmup start engine=%s workload=%s concurrency=%d duration=%ds", e, *workload, *concurrency, *warmup)
		warmStats, err := runWarmup(ctx, db, e, *workload, *concurrency, time.Duration(*warmup)*time.Second, *seedValue, *runID+1_000_000, time.Duration(*opTimeoutSec)*time.Second)
		if err != nil {
			return fmt.Errorf("warmup failed: %w", err)
		}
		if warmStats.interrupted {
			return fmt.Errorf("warmup interrupted; measured phase was not started")
		}
		for name, class := range warmStats.classes {
			warmupCounts[name] = class.counts
		}
		if err := resetWrites(ctx, db, e, io.Discard); err != nil {
			return fmt.Errorf("post-warmup reset failed: %w", err)
		}
		if err := verifyBaseline(ctx, db, e, io.Discard); err != nil {
			return fmt.Errorf("post-warmup baseline gate failed: %w", err)
		}
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		return err
	}
	base := fmt.Sprintf("%s_%s_c%d_r%d_run%d", e, *workload, *concurrency, *repetition, *runID)
	configPath := filepath.Join(*outDir, base+"_config.json")
	if err := saveJSON(configPath, snapshot); err != nil {
		return err
	}
	summary := benchSummary{HarnessVersion: harnessVersion, Engine: e, ServerVersion: snapshot.ServerVersion, RunID: *runID, Repetition: *repetition, Workload: *workload, Seed: *seedValue, Concurrency: *concurrency, Isolation: snapshot.Isolation, WarmupSeconds: *warmup, Warmup: warmupCounts, ConfiguredSeconds: *duration, Status: "running"}
	_, err = runWorkers(ctx, db, e, *workload, *concurrency, time.Duration(*duration)*time.Second, *seedValue, *runID, time.Duration(*opTimeoutSec)*time.Second, true, &summary)
	if err != nil {
		summary.Status = "harness_error"
		summary.Error = err.Error()
		_ = saveJSON(filepath.Join(*outDir, base+"_summary.json"), summary)
		return err
	}
	for class, result := range summary.Classes {
		result.Counts.LatencySamples = result.Counts.SuccessInWindow
		summary.Classes[class] = result
	}
	eventPath := filepath.Join(*outDir, base+"_events.csv.gz")
	summary.RawEventsGzip = eventPath
	if err := writeEvents(eventPath, summary.rawEvents); err != nil {
		summary.Status = "raw_output_failed"
		summary.Error = err.Error()
		_ = saveJSON(filepath.Join(*outDir, base+"_summary.json"), summary)
		return err
	}
	writeCount := int64(0)
	if orderClass, ok := summary.Classes["durable_order_transaction"]; ok {
		writeCount = orderClass.Counts.SuccessInWindow + orderClass.Counts.LateSuccess
	}
	check, checkErr := verifyRunWrites(ctx, db, writeCount)
	summary.WriteIntegrity = check
	if checkErr != nil {
		summary.Status = "integrity_check_failed"
		summary.Error = checkErr.Error()
	} else if !check.Passed {
		summary.Status = "write_integrity_failed"
		summary.Error = "observed committed rows or inventory state did not match successful transaction count"
	}
	summary.rawEvents = nil
	if err := resetWrites(ctx, db, e, io.Discard); err != nil {
		summary.Status = "reset_failed"
		summary.Error = err.Error()
		_ = saveJSON(filepath.Join(*outDir, base+"_summary.json"), summary)
		return err
	}
	if err := verifyBaseline(ctx, db, e, io.Discard); err != nil {
		summary.Status = "baseline_restore_failed"
		summary.Error = err.Error()
		_ = saveJSON(filepath.Join(*outDir, base+"_summary.json"), summary)
		return err
	}
	if err := saveJSON(filepath.Join(*outDir, base+"_summary.json"), summary); err != nil {
		return err
	}
	log.Printf("measurement end engine=%s workload=%s status=%s success=%d errors=%d throughput=%.2f ops/s", e, *workload, summary.Status, summary.Total.Counts.SuccessInWindow, summary.Total.Counts.Failed+summary.Total.Counts.LateFailed, summary.Total.Throughput)
	if summary.Status == "interrupted" {
		return errors.New("measured run interrupted; raw results retained but matrix cell is incomplete")
	}
	if checkErr != nil {
		return checkErr
	}
	if !check.Passed {
		return errors.New(summary.Error)
	}
	return nil
}
