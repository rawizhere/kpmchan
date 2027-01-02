package releases

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync/atomic"
	"time"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/media"
	"github.com/rawizhere/pabochan/internal/store"
)

const (
	pollInterval   = time.Minute
	retryAfter     = time.Hour
	coverBatch     = 25
	maxCoverErrors = 5
)

type Service struct {
	store   *store.Store
	library *media.Library
	source  *source
	wake    chan struct{}
	running atomic.Bool
	checked func(ctx context.Context, newArtists []int64)
}

func New(s *store.Store, l *media.Library) *Service {
	return &Service{store: s, library: l, source: newSource(), wake: make(chan struct{}, 1)}
}

// OnCheck sets what runs after every check, when its artists and releases are saved.
func (s *Service) OnCheck(fn func(ctx context.Context, newArtists []int64)) { s.checked = fn }

func (s *Service) Refresh() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) Running() bool { return s.running.Load() || len(s.wake) > 0 }

func (s *Service) Run(ctx context.Context) {
	timer := time.NewTicker(pollInterval)
	defer timer.Stop()
	checkNow := true
	for {
		settings := s.store.Settings()
		if settings.Releases {
			status, err := s.store.ReleaseStatus(ctx)
			if err != nil && ctx.Err() == nil {
				slog.ErrorContext(ctx, "releases", "err", err)
			}
			if err == nil && (checkNow || due(status, settings.ReleaseHours, time.Now())) {
				s.check(ctx)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
			checkNow = true
		case <-timer.C:
			checkNow = false
		}
	}
}

func due(status board.ReleaseStatus, hours int, now time.Time) bool {
	wait := time.Duration(hours) * time.Hour
	if status.Error != "" {
		wait = min(wait, retryAfter)
	}
	return status.StartedAt == nil || now.Sub(*status.StartedAt) >= wait
}

func (s *Service) check(ctx context.Context) {
	s.running.Store(true)
	defer s.running.Store(false)
	err := s.store.StartReleaseCheck(ctx)
	if err == nil {
		var added []int64
		added, err = s.scan(ctx)
		if s.checked != nil {
			s.checked(ctx, added)
		}
	}
	failure := ""
	if err != nil {
		failure = err.Error()
	}
	if ctx.Err() == nil {
		err = errors.Join(err, s.store.FinishReleaseCheck(ctx, failure))
	}
	if s.store.Settings().ReleaseCovers {
		err = errors.Join(err, s.covers(ctx))
	}
	if err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "releases", "err", err)
	}
}

func (s *Service) scan(ctx context.Context) (newArtists []int64, err error) {
	index, err := s.source.index(ctx)
	if err != nil {
		return nil, err
	}
	known, err := s.store.ReleaseIndex(ctx)
	if err != nil {
		return nil, err
	}
	if newArtists, err = s.artists(ctx, index); err != nil {
		return nil, err
	}
	stale := slices.DeleteFunc(slices.Clone(index), func(e entry) bool {
		modified, ok := known[e.ID]
		return ok && modified.Equal(e.modified)
	})
	for part := range slices.Chunk(stale, detailPage) {
		posts, err := s.posts(ctx, part)
		if err != nil {
			return newArtists, err
		}
		if err := s.store.SaveReleasePosts(ctx, posts); err != nil {
			return newArtists, err
		}
	}
	present := make([]int64, len(index))
	for i, e := range index {
		present[i] = e.ID
	}
	return newArtists, s.store.DropCancelledReleases(ctx, present, board.KoreanToday())
}

func (s *Service) artists(ctx context.Context, index []entry) (added []int64, err error) {
	var groups, soloists []int64
	for _, e := range index {
		groups, soloists = append(groups, e.Groups...), append(soloists, e.Soloists...)
	}
	var all []board.ReleaseArtist
	for _, list := range []struct {
		name string
		ids  []int64
	}{{"group", groups}, {"artist_solo", soloists}} {
		slices.Sort(list.ids)
		found, err := s.source.artists(ctx, list.name, slices.Compact(list.ids))
		if err != nil {
			return nil, err
		}
		all = append(all, found...)
	}
	known, err := s.store.ReleaseArtists(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range all {
		if !slices.ContainsFunc(known, func(k board.ReleaseArtist) bool { return k.ID == a.ID }) {
			added = append(added, a.ID)
		}
	}
	return added, s.store.SaveReleaseArtists(ctx, all, s.store.Settings().ReleaseNewArtists)
}

func (s *Service) posts(ctx context.Context, entries []entry) ([]board.ReleasePost, error) {
	byID := make(map[int64]entry, len(entries))
	ids := make([]int64, len(entries))
	for i, e := range entries {
		byID[e.ID], ids[i] = e, e.ID
	}
	details, err := s.source.details(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []board.ReleasePost
	for _, d := range details {
		e, ok := byID[d.ID]
		if !ok {
			continue
		}
		found := parse(d.Title.Rendered, d.Content.Rendered, d.Excerpt.Rendered)
		if len(found) == 0 {
			slog.WarnContext(ctx, "releases: no dates in a post", "url", d.Link)
		}
		out = append(out, board.ReleasePost{
			ID: d.ID, Modified: e.modified, SourceURL: s.source.link(d.Link), CoverURL: d.cover(), ArtistIDs: e.artists(), Releases: found,
		})
	}
	return out, nil
}

func (s *Service) covers(ctx context.Context) error {
	stale, err := s.store.StaleCovers(ctx)
	if err != nil {
		return err
	}
	failed := 0
	var last error
	for part := range slices.Chunk(stale, coverBatch) {
		if settings := s.store.Settings(); !settings.Releases || !settings.ReleaseCovers {
			return last
		}
		var ids []int64
		var from, names []string
		for _, p := range part {
			if failed == maxCoverErrors || ctx.Err() != nil {
				break
			}
			name, err := s.cover(ctx, p.CoverURL)
			if err != nil {
				failed, last = failed+1, fmt.Errorf("cover of post %d: %w", p.ID, err)
				continue
			}
			failed = 0
			ids, from, names = append(ids, p.ID), append(from, p.CoverURL), append(names, name)
		}
		if len(ids) > 0 {
			if err := s.store.SetReleaseCovers(ctx, ids, from, names); err != nil {
				return err
			}
		}
		if failed == maxCoverErrors {
			return last
		}
	}
	if len(stale) == 0 {
		return nil
	}
	used, err := s.store.ReleaseCovers(ctx)
	if err != nil {
		return err
	}
	return errors.Join(last, s.library.KeepCovers(used))
}

func (s *Service) cover(ctx context.Context, address string) (string, error) {
	src, err := s.source.cover(ctx, address)
	if err != nil {
		return "", err
	}
	return s.library.SaveCover(ctx, src)
}
