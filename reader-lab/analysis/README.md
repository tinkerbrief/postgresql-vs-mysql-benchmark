# Analysis

Run the scripts from the lab root. The harness writes one gzip CSV of measured operation events per run, plus configuration and summary JSON. First run `scripts/recompute.py` to reconcile event counts, nearest-rank percentiles, throughput and write checks. `scripts/validate_matrix.py` checks coverage and paired inputs. `aggregate.py` builds the run and cell tables; `check_cells.py` independently verifies the aggregation. `resources.py` summarizes only samples within the measurement window. `render.py` makes the charts from the checked cell table (Pillow 13).

The full run uses run-level medians and min/max ranges; percentiles are not pooled across repetitions. The total row includes both classes in the mixed workload. CPU and I/O deltas span the first and last samples inside the window, so they cover slightly less than the full window. Memory peak counters can include startup and warmup. Missing counters remain blank.
