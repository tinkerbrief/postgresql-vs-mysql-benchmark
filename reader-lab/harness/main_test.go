package main

import (
	"compress/gzip"
	"encoding/csv"
	"os"
	"path/filepath"
	"testing"
)

func TestSeedAndJoinOracle(t *testing.T) {
	for _, customer := range []int64{1, 2, 5_000, 10_000} {
		orders, total := expectedCustomer(customer)
		if orders != 20 {
			t.Fatalf("customer %d has %d expected orders, want 20", customer, orders)
		}
		if total <= 0 {
			t.Fatalf("customer %d has non-positive expected total %d", customer, total)
		}
	}
	for _, orderID := range []int64{1, 2, 99_999, 200_000} {
		if expectedOrderTotal(orderID) <= 0 {
			t.Fatalf("order %d has non-positive total", orderID)
		}
		for line := int64(0); line < itemsPerOrder; line++ {
			product := seededProductID(orderID, line)
			if product < 1 || product > defaultProducts {
				t.Fatalf("generated product id out of range: %d", product)
			}
		}
	}
}

func TestWriteProductKeysAreUniqueAndOrdered(t *testing.T) {
	for seed := uint64(0); seed < 50_000; seed += 37 {
		ids := writeProductIDs(seed)
		if len(ids) != 3 || ids[0] >= ids[1] || ids[1] >= ids[2] {
			t.Fatalf("seed %d generated non-unique or unsorted products: %v", seed, ids)
		}
		for _, id := range ids {
			if id < 1 || id > defaultProducts {
				t.Fatalf("seed %d generated out-of-range product %d", seed, id)
			}
		}
	}
}

func TestWriteIDRangesDoNotOverlap(t *testing.T) {
	seen := map[int64]bool{}
	for _, runID := range []int64{1, 2, 999, 1_000_001} {
		for worker := 0; worker < 32; worker++ {
			for _, seq := range []int64{1, 25_000_000 - 1} {
				id, err := writeID(runID, worker, seq)
				if err != nil {
					t.Fatal(err)
				}
				if seen[id] {
					t.Fatalf("duplicate generated order ID %d", id)
				}
				seen[id] = true
			}
		}
	}
}

func TestMixedWorkloadRatioAndDriverPlaceholders(t *testing.T) {
	r := rng{state: 15015}
	writes := 0
	const samples = 100_000
	for i := 0; i < samples; i++ {
		if classFor("mixed", r.next()) == "durable_order_transaction" {
			writes++
		}
	}
	if writes < 29_500 || writes > 30_500 {
		t.Fatalf("mixed workload write share=%0.3f, want near 30%%", float64(writes)/samples)
	}
	if bind(Postgres, 3) != "$3" || bind(MySQL, 3) != "?" {
		t.Fatal("engine placeholder binding is incorrect")
	}
}

func TestNearestRankLatencyAndRawEventArchive(t *testing.T) {
	got := latencySummary([]int64{5_000_000, 1_000_000, 4_000_000, 2_000_000, 3_000_000})
	if got.P50MS != 3 || got.P95MS != 5 || got.P99MS != 5 || got.MinMS != 1 || got.MaxMS != 5 {
		t.Fatalf("unexpected nearest-rank summary: %+v", got)
	}
	path := filepath.Join(t.TempDir(), "raw", "events.csv.gz")
	events := []Event{{Class: "point_read", Worker: 0, Sequence: 1, StartOffsetNS: 10, EndOffsetNS: 20, LatencyNS: 10, Outcome: "success"}}
	if err := writeEvents(path, events); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(gz).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[1][0] != "point_read" || rows[1][6] != "success" {
		t.Fatalf("unexpected raw event CSV: %#v", rows)
	}
}
