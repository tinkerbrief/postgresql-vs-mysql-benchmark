# Schema

The SQL files mirror the statements in `harness/main.go`; the harness is the source of truth. Both engines use explicitly assigned integer IDs, integer cents and UTC Unix seconds. Text values are generated ASCII and use binary comparison collations. PostgreSQL uses the C collation; MySQL uses utf8mb4_0900_bin.

```mermaid
erDiagram
  customers ||--o{ orders : owns
  orders ||--|{ order_items : contains
  products ||--o{ order_items : identifies
  products ||--|| inventory : tracks
  customers ||--o{ bench_orders : owns
  bench_orders ||--|{ bench_order_items : contains
  products ||--o{ bench_order_items : identifies
```

The five base tables hold the deterministic synthetic dataset. The two empty scratch tables receive committed orders during write workloads and are recreated between phases. Inventory is restored to its verified baseline between phases. Indexes and constraints appear in each dialect's SQL file.
