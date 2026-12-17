-- Generated from harness schemaStatements and scratchSchemaStatements.
CREATE TABLE customers (id BIGINT PRIMARY KEY, email VARCHAR(120) COLLATE "C" NOT NULL UNIQUE, segment SMALLINT NOT NULL);

CREATE TABLE products (id BIGINT PRIMARY KEY, sku VARCHAR(32) COLLATE "C" NOT NULL UNIQUE, price_cents BIGINT NOT NULL CHECK (price_cents > 0));

CREATE TABLE inventory (product_id BIGINT PRIMARY KEY REFERENCES products(id), quantity BIGINT NOT NULL CHECK (quantity >= 0));

CREATE TABLE orders (id BIGINT PRIMARY KEY, customer_id BIGINT NOT NULL REFERENCES customers(id), created_at_epoch BIGINT NOT NULL, status SMALLINT NOT NULL, total_cents BIGINT NOT NULL CHECK (total_cents >= 0));

CREATE INDEX idx_orders_customer_created ON orders(customer_id, created_at_epoch, id);

CREATE TABLE order_items (order_id BIGINT NOT NULL REFERENCES orders(id), line_no SMALLINT NOT NULL, product_id BIGINT NOT NULL REFERENCES products(id), quantity SMALLINT NOT NULL CHECK (quantity > 0), unit_price_cents BIGINT NOT NULL CHECK (unit_price_cents > 0), line_total_cents BIGINT NOT NULL CHECK (line_total_cents > 0), PRIMARY KEY (order_id, line_no));

CREATE INDEX idx_order_items_product ON order_items(product_id);

CREATE TABLE bench_orders (id BIGINT PRIMARY KEY, customer_id BIGINT NOT NULL REFERENCES customers(id), created_at_epoch BIGINT NOT NULL, status SMALLINT NOT NULL, total_cents BIGINT NOT NULL CHECK (total_cents >= 0));

CREATE INDEX idx_bench_orders_customer_created ON bench_orders(customer_id, created_at_epoch, id);

CREATE TABLE bench_order_items (order_id BIGINT NOT NULL REFERENCES bench_orders(id), line_no SMALLINT NOT NULL, product_id BIGINT NOT NULL REFERENCES products(id), quantity SMALLINT NOT NULL CHECK (quantity > 0), unit_price_cents BIGINT NOT NULL CHECK (unit_price_cents > 0), line_total_cents BIGINT NOT NULL CHECK (line_total_cents > 0), PRIMARY KEY (order_id, line_no));

CREATE INDEX idx_bench_order_items_product ON bench_order_items(product_id);
