package rooms

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/posting"
	"github.com/rawizhere/pabochan/internal/store"
)

func (s *Service) changeAndNotify(id int64, write func() error) error {
	if err := write(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changed[id] = true
	return nil
}

type SubmitResult struct {
	board.Link
	Added, Total int
}

// Submission is a checked video form. Send looks the link up on YouTube and saves Post once the caller has signed it.
type Submission struct {
	Post store.NewPost
	Send func(signed store.NewPost) (SubmitResult, error)
}

func (s *Service) Prepare(ctx context.Context, posts *posting.Service, n store.NewPost, link string, wantPlaylist bool) (Submission, error) {
	playlist, videoID := PlaylistID(link, !wantPlaylist), ""
	var body string
	if wantPlaylist || playlist != "" {
		if !s.store.Settings().RoomPlaylists {
			return Submission{}, board.Invalid("Playlist import is disabled.")
		}
		if playlist == "" {
			return Submission{}, board.Invalid("Paste a link to a YouTube playlist.")
		}
		body = "https://www.youtube.com/playlist?list=" + playlist
	} else {
		if videoID = VideoID(link); videoID == "" {
			return Submission{}, board.Invalid("Paste a link to a YouTube video.")
		}
		body = "https://www.youtube.com/watch?v=" + videoID
	}
	if !s.Ready() {
		return Submission{}, ErrYouTubeDown
	}
	if n.ThreadID != 0 {
		if err := s.store.CheckVideo(ctx, n, videoID); err != nil {
			return Submission{}, err
		}
	} else {
		if n.Room == nil {
			return Submission{}, board.ErrNotFound
		}
		n.Body = body
		if err := CheckOptions(*n.Room); err != nil {
			return Submission{}, err
		}
		if err := posts.Check(ctx, n, nil); err != nil {
			return Submission{}, err
		}
	}
	return Submission{Post: n, Send: func(signed store.NewPost) (SubmitResult, error) {
		if playlist != "" {
			videos, err := s.lookup.Playlist(ctx, playlist)
			if err != nil {
				return SubmitResult{}, err
			}
			signed.Videos = videos
		} else {
			video, err := s.lookup.Video(ctx, videoID)
			if err != nil {
				return SubmitResult{}, err
			}
			signed.Video = &video
		}
		if signed.ThreadID != 0 {
			return s.enqueue(ctx, signed)
		}
		link, err := posts.Create(ctx, signed, nil)
		return SubmitResult{Link: link}, err
	}}, nil
}

func (s *Service) enqueue(ctx context.Context, n store.NewPost) (SubmitResult, error) {
	result := SubmitResult{Link: board.Link{ThreadID: n.ThreadID}}
	err := s.changeAndNotify(n.ThreadID, func() error {
		if n.Video != nil {
			return s.store.AddVideo(ctx, n)
		}
		result.Total = len(n.Videos)
		var err error
		result.Added, err = s.store.AddPlaylist(ctx, n, n.Videos)
		return err
	})
	return result, err
}

func (s *Service) ClearQueue(ctx context.Context, id int64, by store.RoomActor) error {
	return s.changeAndNotify(id, func() error { return s.store.ClearQueue(ctx, id, by) })
}

func (s *Service) ShuffleOwnVideos(ctx context.Context, id int64, by store.RoomActor) error {
	return s.changeAndNotify(id, func() error { return s.store.ShuffleOwnVideos(ctx, id, by) })
}

func (s *Service) Up(ctx context.Context, id, video int64, by store.RoomActor) error {
	return s.changeAndNotify(id, func() error { return s.store.UpVideo(ctx, id, video, by) })
}

func (s *Service) Move(ctx context.Context, id, video int64, by store.RoomActor, dir string, own bool) error {
	return s.changeAndNotify(id, func() error { return s.store.MoveVideo(ctx, id, video, by, dir, own) })
}

func (s *Service) Skip(ctx context.Context, id, video int64, by store.RoomActor) error {
	return s.changeAndNotify(id, func() error { return s.store.SkipVideo(ctx, id, video, by, s.audience(id, by)) })
}

func (s *Service) Control(ctx context.Context, id int64, by store.RoomActor, action string, seconds int) error {
	return s.changeAndNotify(id, func() error { return s.store.ControlRoom(ctx, id, by, action, seconds) })
}

func (s *Service) Update(ctx context.Context, id int64, by store.RoomActor, name string, options store.NewRoom) error {
	if err := CheckOptions(options); err != nil {
		return err
	}
	if name == "" {
		return board.Invalid("Enter a room name.")
	}
	if utf8.RuneCountInString(name) > board.MaxSubject {
		return board.Invalid("The name is longer than 100 characters.")
	}
	return s.changeAndNotify(id, func() error { return s.store.UpdateRoom(ctx, id, by, name, options) })
}

func (s *Service) Archive(ctx context.Context, id int64, by store.RoomActor) error {
	return s.changeAndNotify(id, func() error { return s.store.ArchiveRoom(ctx, id, by) })
}

func CheckOptions(options store.NewRoom) error {
	if !slices.Contains(board.RoomLengths, options.MaxSeconds) {
		return board.Invalid("Pick a video length from the list.")
	}
	if !slices.Contains(board.RoomRepeats, options.RepeatSeconds) {
		return board.Invalid("Choose how often a video may repeat from the list.")
	}
	return nil
}

var playlistIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{10,64}$`)

// PlaylistID returns "" for a link without a playlist. With strict, a video that plays inside a playlist does not count.
func PlaylistID(link string, strict bool) string {
	link = board.NormalizeLine(link)
	if link == "" {
		return ""
	}
	if !strings.Contains(link, "://") {
		link = "https://" + link
	}
	u, err := url.Parse(link)
	if err != nil || u.User != nil || u.Port() != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	switch strings.ToLower(u.Hostname()) {
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com", "www.youtube-nocookie.com", "youtu.be":
	default:
		return ""
	}
	if strict && u.Path != "/playlist" {
		return ""
	}
	id := u.Query().Get("list")
	if !playlistIDPattern.MatchString(id) {
		return ""
	}
	return id
}

// VideoID returns "" for a link that is not a YouTube video.
func VideoID(link string) string {
	link = board.NormalizeLine(link)
	if !strings.Contains(link, "://") {
		link = "https://" + link
	}
	if p := board.MediaPreview(link); p.Kind == "youtube" {
		return p.ID
	}
	return ""
}
