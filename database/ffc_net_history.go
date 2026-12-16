package database

// Batch 47 (owner @totomam, "Yes to both"): a 30-day network history per profile, so the same-network anti-alt rule
// (gpcm/ffc_same_origin.go) also catches a pair that shared a home connection in the last 30 days but plays from two
// networks now (one of them on mobile data). Only a keyed hash of the network prefix (IPv4 /24, IPv6 /64) is stored,
// never an address: gpcm computes it with a key derived from the config's apiSecret, which is not in the database.
// Rows older than NetHistoryDays are deleted at the profile's next login and by `wwfc purge`.

const NetHistoryDays = 30

const ffcNetHistoryTable = `
CREATE TABLE IF NOT EXISTS public.ffc_net_history (
	profile_id bigint NOT NULL,
	net bytea NOT NULL CHECK (octet_length(net) <= 32),
	last_seen timestamp with time zone NOT NULL DEFAULT now(),
	PRIMARY KEY (profile_id, net)
);
CREATE INDEX IF NOT EXISTS ffc_net_history_last_seen_idx ON public.ffc_net_history (last_seen);
`

func (c *Connection) CreateNetHistoryTable() error {
	ctx, cancel := c.migrateCtx()
	defer cancel()
	_, err := c.pool.Exec(ctx, ffcNetHistoryTable)
	return err
}

const (
	// One round trip per login (audit S8): store this login's network, drop the profile's expired rows and read the
	// rest. The SELECT sees the table as it was before the statement, so the caller adds this login's hash itself.
	netHistoryRecord = `WITH up AS (
			INSERT INTO public.ffc_net_history (profile_id, net, last_seen) SELECT $1::bigint, $2::bytea, now() WHERE octet_length($2::bytea) > 0
			ON CONFLICT (profile_id, net) DO UPDATE SET last_seen = now()),
		del AS (DELETE FROM public.ffc_net_history WHERE profile_id = $1 AND last_seen < now() - make_interval(days => $3))
		SELECT net FROM public.ffc_net_history WHERE profile_id = $1 AND last_seen >= now() - make_interval(days => $3)`
	netHistoryPurge = `DELETE FROM public.ffc_net_history WHERE last_seen < now() - make_interval(days => $1)`
)

// RecordNetwork stores net (a keyed hash; nil or empty = only read) as seen now for the profile, drops the
// profile's rows older than NetHistoryDays and returns the profile's network hashes in that window as they were
// before this call (net itself is not in the result unless it was already stored).
func (c *Connection) RecordNetwork(pid uint32, net []byte) ([][]byte, error) {
	ctx, cancel := c.callCtx()
	defer cancel()
	if net == nil {
		net = []byte{}
	}
	rows, err := c.pool.Query(ctx, netHistoryRecord, int64(pid), net, NetHistoryDays)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][]byte
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// PurgeNetHistory deletes every network-history row older than NetHistoryDays (wwfc purge).
func (c *Connection) PurgeNetHistory() (int64, error) {
	ctx, cancel := c.migrateCtx()
	defer cancel()
	tag, err := c.pool.Exec(ctx, netHistoryPurge, NetHistoryDays)
	return tag.RowsAffected(), err
}
