\set ON_ERROR_STOP on
BEGIN;
SET LOCAL ROLE adsb_hub;
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '4min';
SET LOCAL work_mem = '64MB';

CREATE FUNCTION pg_temp.rewrite_legacy_chunk(target regclass)
RETURNS TABLE(rewritten bigint, rows_verified bigint) LANGUAGE plpgsql AS $$
DECLARE
    prefix text;
    old_count bigint;
    old_checksum numeric;
    new_checksum numeric;
    legacy_count bigint;
    payload text := 'ROW(receiver_id, hex, flight, lat, lon, alt_baro, on_ground, gs, track, position_at, position_at_approximate, ingested_at, telemetry)::text';
    verify_query text;
BEGIN
    SELECT 'a:' || to_char(range_start AT TIME ZONE 'UTC', 'YYYYMMDD') INTO STRICT prefix
    FROM timescaledb_information.chunks
    WHERE hypertable_schema = 'public' AND hypertable_name = 'position_points'
      AND format('%I.%I', chunk_schema, chunk_name)::regclass = target
      AND is_compressed AND range_end <= now() - interval '1 day';

    PERFORM decompress_chunk(target, false);
    verify_query := format('SELECT count(*), sum(hashtextextended(%s, 0)) FROM %s', payload, target);
    EXECUTE verify_query INTO old_count, old_checksum;
    -- Legacy keys remain untouched, so a retried upload still matches its original key.
    EXECUTE format('SELECT count(*) FROM %s p WHERE p.event_sequence IS NULL
        AND EXISTS (SELECT FROM position_event_keys k WHERE k.receiver_id = p.receiver_id AND k.event_id = p.event_id)', target)
        INTO legacy_count;
    EXECUTE format('WITH ids AS (
            SELECT ctid AS tid, row_number() OVER (ORDER BY receiver_id, position_at, event_id COLLATE "C") AS seq
            FROM %1$s WHERE event_sequence IS NULL
        ) UPDATE %1$s p SET event_id = $1, event_sequence = ids.seq FROM ids WHERE p.ctid = ids.tid', target)
        USING prefix;
    GET DIAGNOSTICS rewritten = ROW_COUNT;
    IF rewritten <> legacy_count THEN
        RAISE EXCEPTION 'Legacy dedup key missing in %', target;
    END IF;

    PERFORM compress_chunk(target, false);
    EXECUTE verify_query INTO rows_verified, new_checksum;
    IF (old_count, old_checksum) IS DISTINCT FROM (rows_verified, new_checksum) THEN
        RAISE EXCEPTION 'Stored payload changed in %', target;
    END IF;
    RETURN NEXT;
END;
$$;

SELECT * FROM pg_temp.rewrite_legacy_chunk(:'chunk'::regclass);
COMMIT;
