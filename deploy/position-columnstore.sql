\set ON_ERROR_STOP on
BEGIN;
SET LOCAL ROLE adsb_hub;
SET LOCAL lock_timeout = '5s';
LOCK TABLE position_points IN ACCESS EXCLUSIVE MODE;

CREATE TABLE position_points_next (LIKE position_points INCLUDING DEFAULTS);
ALTER TABLE position_points_next ADD FOREIGN KEY (receiver_id) REFERENCES receivers(id);
SELECT create_hypertable('position_points_next', by_range('position_at', INTERVAL '1 day'), create_default_indexes => false);
INSERT INTO position_points_next SELECT * FROM position_points ORDER BY position_at;

-- A hypertable cannot enforce uniqueness across time chunks without a separate key table.
CREATE TABLE position_event_keys (receiver_id text NOT NULL, event_id text NOT NULL);
INSERT INTO position_event_keys SELECT receiver_id, event_id FROM position_points;
ALTER TABLE position_event_keys ADD PRIMARY KEY (receiver_id, event_id);
CREATE FUNCTION reserve_position_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO position_event_keys(receiver_id, event_id) VALUES (NEW.receiver_id, NEW.event_id)
  ON CONFLICT DO NOTHING;
  IF NOT FOUND THEN RETURN NULL; END IF;
  RETURN NEW;
END;
$$;
CREATE TRIGGER reserve_position_event BEFORE INSERT ON position_points_next
FOR EACH ROW EXECUTE FUNCTION reserve_position_event();

ALTER TABLE position_points_next SET (timescaledb.enable_columnstore = true,
    timescaledb.segmentby = 'receiver_id,hex', timescaledb.orderby = 'position_at DESC');
CREATE INDEX position_points_next_track_idx ON position_points_next(receiver_id, hex, position_at);
CREATE INDEX position_points_next_live_idx ON position_points_next(position_at);

DO $$
BEGIN
  IF (SELECT (count(*), sum(hashtextextended(p::text, 0))) FROM position_points p)
     IS DISTINCT FROM
     (SELECT (count(*), sum(hashtextextended(p::text, 0))) FROM position_points_next p) THEN
    RAISE EXCEPTION 'Position copy count or checksum differs';
  END IF;
END;
$$;
ALTER TABLE position_points RENAME TO position_points_before_columnstore;
ALTER INDEX position_points_track_idx RENAME TO position_points_before_columnstore_track_idx;
ALTER INDEX position_points_live_idx RENAME TO position_points_before_columnstore_live_idx;
ALTER TABLE position_points_next RENAME TO position_points;
ALTER INDEX position_points_next_track_idx RENAME TO position_points_track_idx;
ALTER INDEX position_points_next_live_idx RENAME TO position_points_live_idx;
CALL add_columnstore_policy('position_points', after => INTERVAL '1 day');
COMMIT;
