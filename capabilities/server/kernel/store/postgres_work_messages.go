package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

type WorkMessageSearchStorage interface {
	SearchWorkMessages(ctx context.Context, tenant string, channels []string, q string, filesOnly bool, limit int) ([]string, error)
}

var workMessagesSchema = []string{
	`create table if not exists runtime_work_messages (
		tenant text not null,
		id text not null,
		channel text not null,
		seq integer not null default 0,
		thread_root text not null default '',
		by_member text not null default '',
		at_time timestamptz not null default 'epoch',
		retracted boolean not null default false,
		has_files boolean not null default false,
		refs text[] not null default '{}',
		search_text text not null default '',
		tsv tsvector generated always as (to_tsvector('simple', search_text)) stored,
		primary key(tenant, id)
	)`,
	`create index if not exists runtime_work_messages_channel_seq on runtime_work_messages(tenant, channel, seq desc)`,
	`create index if not exists runtime_work_messages_refs on runtime_work_messages using gin(refs)`,
	`create index if not exists runtime_work_messages_tsv on runtime_work_messages using gin(tsv)`,
}

func (j *Postgres) queueWorkMessages(queue func(string, ...any) error, tenant string, records []StateRecord) error {
	for _, r := range records {
		if r.Type != "work.message" {
			continue
		}
		var env struct {
			Archived bool `json:"archived"`
			Value    struct {
				Archived    bool      `json:"archived"`
				Channel     string    `json:"channel"`
				Seq         int       `json:"seq"`
				ThreadRoot  string    `json:"threadRoot"`
				ThreadTopic string    `json:"threadTopic"`
				By          string    `json:"by"`
				At          time.Time `json:"at"`
				Body        string    `json:"body"`
				Refs        []string  `json:"refs"`
				RetractedAt time.Time `json:"retractedAt"`
				Attachments []struct {
					Name string `json:"name"`
				} `json:"attachments"`
			} `json:"value"`
		}
		if json.Unmarshal(r.Image, &env) != nil || env.Archived || env.Value.Archived || !env.Value.RetractedAt.IsZero() || env.Value.Channel == "" {
			if err := queue(`delete from runtime_work_messages where tenant=$1 and id=$2`, tenant, r.ID); err != nil {
				return err
			}
			continue
		}
		parts := []string{env.Value.Body}
		if strings.TrimSpace(env.Value.ThreadTopic) != "" {
			parts = append(parts, env.Value.ThreadTopic)
		}
		for _, att := range env.Value.Attachments {
			if strings.TrimSpace(att.Name) != "" {
				parts = append(parts, att.Name)
			}
		}
		parts = append(parts, env.Value.Refs...)
		refs := env.Value.Refs
		if refs == nil {
			refs = []string{}
		}
		at := env.Value.At.UTC()
		if at.IsZero() {
			at = time.Unix(0, 0).UTC()
		}
		if err := queue(`insert into runtime_work_messages(tenant,id,channel,seq,thread_root,by_member,at_time,retracted,has_files,refs,search_text)
			values($1,$2,$3,$4,$5,$6,$7,false,$8,$9,$10)
			on conflict(tenant,id) do update set channel=excluded.channel,seq=excluded.seq,thread_root=excluded.thread_root,by_member=excluded.by_member,at_time=excluded.at_time,retracted=false,has_files=excluded.has_files,refs=excluded.refs,search_text=excluded.search_text`,
			tenant, r.ID, env.Value.Channel, env.Value.Seq, env.Value.ThreadRoot, env.Value.By, at, len(env.Value.Attachments) > 0, refs, strings.Join(parts, " ")); err != nil {
			return err
		}
	}
	return nil
}

func escapeILIKE(s string) string {
	s = strings.ReplaceAll(s, `\`, `\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	return strings.ReplaceAll(s, `_`, `\_`)
}

func (j *Postgres) SearchWorkMessages(ctx context.Context, tenant string, channels []string, q string, filesOnly bool, limit int) ([]string, error) {
	if len(channels) == 0 || limit <= 0 {
		return []string{}, nil
	}
	needle := strings.TrimSpace(q)
	rows, err := j.readPool.Query(ctx, `select id from runtime_work_messages
		where tenant=$1 and not retracted and channel=any($2::text[])
		and (not $3::boolean or has_files)
		and ($4::text='' or tsv @@ websearch_to_tsquery('simple', $4) or search_text ilike '%' || $5 || '%' escape '\')
		order by at_time desc, id desc limit $6`,
		tenant, channels, filesOnly, needle, escapeILIKE(needle), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
