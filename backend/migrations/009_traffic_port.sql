ALTER TABLE environment_targets ADD COLUMN traffic_port integer NOT NULL DEFAULT 18080 CHECK(traffic_port BETWEEN 1024 AND 65535);
CREATE UNIQUE INDEX environment_targets_server_port ON environment_targets(server_id,traffic_port);
