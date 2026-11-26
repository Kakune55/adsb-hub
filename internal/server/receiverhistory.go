package server

import (
	"encoding/json"
	"math"
	"net/http"
	"time"
)

type receiverReading struct {
	At              time.Time `json:"at"`
	Rate            *float64  `json:"rate,omitempty"`
	Gain            *float64  `json:"gain,omitempty"`
	Signal          *float64  `json:"signal,omitempty"`
	Noise           *float64  `json:"noise,omitempty"`
	Peak            *float64  `json:"peak,omitempty"`
	Strong          *float64  `json:"strong_pct,omitempty"`
	Dropped         *int64    `json:"dropped,omitempty"`
	Lost            *int64    `json:"lost,omitempty"`
	Targets         *int      `json:"targets,omitempty"`
	WithoutPosition *int      `json:"without_position,omitempty"`
	Uptime          *float64  `json:"uptime,omitempty"`
}

func (s *receiverReading) addDecoderStats(raw []byte) {
	var snapshot struct {
		Last struct {
			Local struct {
				Peak     *float64 `json:"peak_signal"`
				Strong   *int64   `json:"strong_signals"`
				Accepted []int64  `json:"accepted"`
				Dropped  *int64   `json:"samples_dropped"`
				Lost     *int64   `json:"samples_lost"`
			} `json:"local"`
		} `json:"last1min"`
	}
	if json.Unmarshal(raw, &snapshot) != nil {
		return
	}
	local := snapshot.Last.Local
	s.Peak, s.Dropped, s.Lost = local.Peak, local.Dropped, local.Lost
	var accepted float64
	for _, n := range local.Accepted {
		if n < 0 {
			return
		}
		accepted += float64(n)
	}
	if local.Strong != nil && *local.Strong >= 0 && accepted > 0 && float64(*local.Strong) <= accepted {
		pct := float64(*local.Strong) * 100 / accepted
		s.Strong = &pct
	}
}

func (a api) receiverHistory(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	id := params.Get("receiver_id")
	span := receiverSpan(params.Get("hours"))
	if id == "" || span == 0 {
		http.Error(w, "provide receiver_id and hours (1, 6, or 24)", http.StatusBadRequest)
		return
	}
	to := time.Now().UTC()
	from := to.Add(-span)
	a.writeReceiverHistory(w, r, id, from, to)
}

func receiverSpan(hours string) time.Duration {
	switch hours {
	case "1":
		return time.Hour
	case "6":
		return 6 * time.Hour
	case "", "24":
		return 24 * time.Hour
	}
	return 0
}

func (a api) writeReceiverHistory(w http.ResponseWriter, r *http.Request, id string, from, to time.Time) {
	rows, err := a.db.Query(r.Context(), `SELECT DISTINCT ON (date_trunc('minute', sampled_at), source)
		date_trunc('minute', sampled_at), source, messages_per_second, gain_db, signal_dbfs, noise_dbfs,
		aircraft_with_pos, aircraft_without_pos, uptime_seconds,
		CASE WHEN source = 'stats' THEN jsonb_build_object('last1min', jsonb_build_object('local', raw #> '{last1min,local}')) END
		FROM receiver_status WHERE receiver_id = $1 AND source IN ('stats', 'status') AND sampled_at >= $2 AND sampled_at <= $3
		ORDER BY date_trunc('minute', sampled_at), source, sampled_at DESC, collected_at DESC, event_id DESC`, id, from, to)
	if err != nil {
		dbError(w, err)
		return
	}
	defer rows.Close()
	readings := []receiverReading{}
	for rows.Next() {
		var sample receiverReading
		var source string
		var raw []byte
		if err := rows.Scan(&sample.At, &source, &sample.Rate, &sample.Gain, &sample.Signal, &sample.Noise, &sample.Targets, &sample.WithoutPosition, &sample.Uptime, &raw); err != nil {
			dbError(w, err)
			return
		}
		i := len(readings) - 1
		if i < 0 || !readings[i].At.Equal(sample.At) {
			readings = append(readings, receiverReading{At: sample.At.UTC()})
			i++
		}
		row := &readings[i]
		if source == "stats" {
			row.Rate, row.Gain, row.Signal, row.Noise = sample.Rate, sample.Gain, sample.Signal, sample.Noise
			row.addDecoderStats(raw)
		} else {
			row.Targets, row.WithoutPosition, row.Uptime = sample.Targets, sample.WithoutPosition, sample.Uptime
		}
		for _, field := range []**float64{&row.Rate, &row.Gain, &row.Signal, &row.Noise, &row.Peak, &row.Uptime} {
			if *field != nil && (math.IsNaN(**field) || math.IsInf(**field, 0)) {
				*field = nil
			}
		}
	}
	if err := rows.Err(); err != nil {
		dbError(w, err)
		return
	}
	writeJSON(w, struct {
		From     time.Time         `json:"from"`
		To       time.Time         `json:"to"`
		Readings []receiverReading `json:"readings"`
	}{from, to, readings})
}

func (a api) receiverCoverage(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query()
	id, span := p.Get("receiver_id"), receiverSpan(p.Get("hours"))
	if id == "" || span == 0 {
		http.Error(w, "provide receiver_id and hours (1, 6, or 24)", http.StatusBadRequest)
		return
	}
	to := time.Now().UTC()
	mid, from := to.Add(-span), to.Add(-2*span)
	rows, err := a.db.Query(r.Context(), `WITH origin AS (
		SELECT radians(lat) AS lat, radians(lon) AS lon FROM receiver_status
		WHERE receiver_id = $1 AND source = 'receiver' AND lat BETWEEN -90 AND 90 AND lon BETWEEN -180 AND 180
		ORDER BY sampled_at DESC, collected_at DESC, event_id DESC LIMIT 1
	), positions AS (
		SELECT p.position_at >= $3 AS recent, CASE WHEN p.on_ground THEN 0 WHEN p.alt_baro IS NULL THEN -1
			WHEN p.alt_baro < 10000 THEN 0 WHEN p.alt_baro < 25000 THEN 1 ELSE 2 END AS band,
			o.lat AS a, radians(p.lat) AS b, radians(p.lon)-o.lon AS d
		FROM position_points p CROSS JOIN origin o WHERE p.receiver_id = $1 AND p.position_at >= $2 AND p.position_at < $4
	), observation AS (
		SELECT recent, band, (floor((degrees(atan2(sin(d)*cos(b), cos(a)*sin(b)-sin(a)*cos(b)*cos(d)))+375)/30)::int % 12) AS sector,
			12742*asin(sqrt(LEAST(1, sin((b-a)/2)^2 + cos(a)*cos(b)*sin(d/2)^2))) AS km FROM positions
	)
	SELECT recent, band, sector, count(*), percentile_cont(0.95) WITHIN GROUP (ORDER BY km)
	FROM observation GROUP BY recent, GROUPING SETS ((band, sector), (sector)) ORDER BY recent, band NULLS FIRST, sector`, id, from, mid, to)
	if err != nil {
		dbError(w, err)
		return
	}
	defer rows.Close()
	type sector struct {
		Recent bool    `json:"recent"`
		Band   *int    `json:"band"`
		Sector int     `json:"sector"`
		Count  int     `json:"count"`
		KM     float64 `json:"km"`
	}
	sectors := []sector{}
	for rows.Next() {
		var s sector
		if err := rows.Scan(&s.Recent, &s.Band, &s.Sector, &s.Count, &s.KM); err != nil {
			dbError(w, err)
			return
		}
		sectors = append(sectors, s)
	}
	if err := rows.Err(); err != nil {
		dbError(w, err)
		return
	}
	writeJSON(w, struct {
		From    time.Time `json:"from"`
		Mid     time.Time `json:"mid"`
		To      time.Time `json:"to"`
		Sectors []sector  `json:"sectors"`
	}{from, mid, to, sectors})
}
