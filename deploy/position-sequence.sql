\set ON_ERROR_STOP on
BEGIN;
SET LOCAL ROLE adsb_hub;
SET LOCAL lock_timeout = '5s';

ALTER TABLE position_points ADD COLUMN IF NOT EXISTS event_sequence bigint;
CREATE TABLE IF NOT EXISTS position_sequence_keys (
    receiver_id text NOT NULL,
    queue_epoch bigint NOT NULL,
    event_sequence bigint NOT NULL,
    PRIMARY KEY (receiver_id, queue_epoch, event_sequence)
);

CREATE OR REPLACE FUNCTION reserve_position_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.event_id ~ '^s:[0-9a-f]{16}:[0-9]{18}$' THEN
    NEW.event_sequence := right(NEW.event_id, 18)::bigint;
    INSERT INTO position_sequence_keys(receiver_id, queue_epoch, event_sequence)
    VALUES (NEW.receiver_id, ('x' || substr(NEW.event_id, 3, 16))::bit(64)::bigint, NEW.event_sequence)
    ON CONFLICT DO NOTHING;
    IF NOT FOUND THEN RETURN NULL; END IF;
    NEW.event_id := left(NEW.event_id, 18);
  ELSE
    INSERT INTO position_event_keys(receiver_id, event_id) VALUES (NEW.receiver_id, NEW.event_id)
    ON CONFLICT DO NOTHING;
    IF NOT FOUND THEN RETURN NULL; END IF;
  END IF;
  RETURN NEW;
END;
$$;
COMMIT;
