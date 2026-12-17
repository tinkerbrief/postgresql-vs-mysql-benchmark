### Successful throughput

Operations per second, median of three runs (minimum–maximum). An order operation is one committed transaction.

| Workload | Clients | PostgreSQL | MySQL |
|---|---:|---:|---:|
| Point read | 1 | 9,209 (8,980–9,249) | 3,766 (3,654–3,816) |
| Point read | 8 | 33,043 (32,847–33,168) | 11,852 (11,743–11,895) |
| Point read | 32 | 35,539 (35,370–35,773) | 13,919 (13,775–14,416) |
| Join | 1 | 4,658 (4,458–4,675) | 1,797 (1,766–1,821) |
| Join | 8 | 14,766 (14,333–14,906) | 5,963 (5,943–6,009) |
| Join | 32 | 14,100 (14,087–14,186) | 5,799 (5,772–5,893) |
| Order | 1 | 699 (698–703) | 248 (247–255) |
| Order | 8 | 2,791 (2,703–2,796) | 955 (953–981) |
| Order | 32 | 3,207 (3,195–3,231) | 1,190 (1,169–1,192) |
| Mixed | 1 | 1,920 (1,867–1,935) | 705 (702–711) |
| Mixed | 8 | 7,517 (7,414–7,530) | 2,682 (2,676–2,713) |
| Mixed | 32 | 8,605 (8,388–8,703) | 3,072 (3,015–3,108) |

### Tail latency

Milliseconds, median of each run’s p95 (minimum–maximum of the three p95 values).

| Workload | Clients | PostgreSQL | MySQL |
|---|---:|---:|---:|
| Point read | 1 | 0.136 (0.136–0.141) | 0.345 (0.339–0.362) |
| Point read | 8 | 0.432 (0.428–0.433) | 1.220 (1.211–1.232) |
| Point read | 32 | 1.954 (1.943–1.963) | 4.891 (4.841–4.994) |
| Join | 1 | 0.286 (0.282–0.306) | 0.773 (0.762–0.787) |
| Join | 8 | 0.894 (0.891–0.924) | 2.299 (2.269–2.301) |
| Join | 32 | 4.190 (4.121–4.381) | 10.131 (10.082–10.240) |
| Order | 1 | 1.829 (1.807–1.859) | 5.447 (5.204–5.505) |
| Order | 8 | 4.561 (4.523–4.715) | 13.467 (12.936–13.517) |
| Order | 32 | 18.041 (17.843–18.422) | 51.954 (51.004–52.345) |
| Mixed | 1 | 1.552 (1.529–1.587) | 4.267 (4.260–4.293) |
| Mixed | 8 | 3.540 (3.531–3.579) | 9.756 (9.740–9.920) |
| Mixed | 32 | 13.708 (13.502–14.050) | 38.378 (37.826–39.633) |

### Mixed workload by operation

Each value is the median of three run-level values. Reads and committed orders are counted separately.

| Engine | Clients | Reads/s | Orders/s | Read p95 ms | Order p95 ms |
|---|---:|---:|---:|---:|---:|
| PostgreSQL | 1 | 1,348 | 572 | 0.211 | 1.814 |
| PostgreSQL | 8 | 5,262 | 2,255 | 0.510 | 4.783 |
| PostgreSQL | 32 | 6,026 | 2,578 | 2.347 | 18.469 |
| MySQL | 1 | 494 | 212 | 0.584 | 5.126 |
| MySQL | 8 | 1,880 | 801 | 1.280 | 13.441 |
| MySQL | 32 | 2,155 | 917 | 5.915 | 55.281 |
