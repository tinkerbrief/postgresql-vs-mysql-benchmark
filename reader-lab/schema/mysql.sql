-- Generated from harness schemaStatements and scratchSchemaStatements.
CREATE TABLE customers (id BIGINT PRIMARY KEY, email VARCHAR(120) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_bin NOT NULL UNIQUE, segment SMALLINT NOT NULL) ENGINE=InnoDB;

CREATE TABLE products (id BIGINT PRIMARY KEY, sku VARCHAR(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_bin NOT NULL UNIQUE, price_cents BIGINT NOT NULL, CHECK (price_cents > 0)) ENGINE=InnoDB;

CREATE TABLE inventory (product_id BIGINT PRIMARY KEY, quantity BIGINT NOT NULL, CHECK (quantity >= 0), CONSTRAINT fk_inventory_product FOREIGN KEY (product_id) REFERENCES products(id)) ENGINE=InnoDB;

CREATE TABLE orders (id BIGINT PRIMARY KEY, customer_id BIGINT NOT NULL, created_at_epoch BIGINT NOT NULL, status SMALLINT NOT NULL, total_cents BIGINT NOT NULL, CHECK (total_cents >= 0), CONSTRAINT fk_orders_customer FOREIGN KEY (customer_id) REFERENCES customers(id), KEY idx_orders_customer_created(customer_id, created_at_epoch, id)) ENGINE=InnoDB;

CREATE TABLE order_items (order_id BIGINT NOT NULL, line_no SMALLINT NOT NULL, product_id BIGINT NOT NULL, quantity SMALLINT NOT NULL, unit_price_cents BIGINT NOT NULL, line_total_cents BIGINT NOT NULL, CHECK (quantity > 0), CHECK (unit_price_cents > 0), CHECK (line_total_cents > 0), PRIMARY KEY (order_id, line_no), KEY idx_order_items_product(product_id), CONSTRAINT fk_order_items_order FOREIGN KEY (order_id) REFERENCES orders(id), CONSTRAINT fk_order_items_product FOREIGN KEY (product_id) REFERENCES products(id)) ENGINE=InnoDB;

CREATE TABLE bench_orders (id BIGINT PRIMARY KEY, customer_id BIGINT NOT NULL, created_at_epoch BIGINT NOT NULL, status SMALLINT NOT NULL, total_cents BIGINT NOT NULL, CHECK (total_cents >= 0), CONSTRAINT fk_bench_orders_customer FOREIGN KEY (customer_id) REFERENCES customers(id), KEY idx_bench_orders_customer_created(customer_id, created_at_epoch, id)) ENGINE=InnoDB;

CREATE TABLE bench_order_items (order_id BIGINT NOT NULL, line_no SMALLINT NOT NULL, product_id BIGINT NOT NULL, quantity SMALLINT NOT NULL, unit_price_cents BIGINT NOT NULL, line_total_cents BIGINT NOT NULL, CHECK (quantity > 0), CHECK (unit_price_cents > 0), CHECK (line_total_cents > 0), PRIMARY KEY (order_id, line_no), KEY idx_bench_order_items_product(product_id), CONSTRAINT fk_bench_items_order FOREIGN KEY (order_id) REFERENCES bench_orders(id), CONSTRAINT fk_bench_items_product FOREIGN KEY (product_id) REFERENCES products(id)) ENGINE=InnoDB;
