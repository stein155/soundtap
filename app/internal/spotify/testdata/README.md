# Spotify podcast answers

Read-only captures from a SoundTouch Wireless Link Adapter on a SoundTap development build
(commit 23a21f67) on 2026-12-24, through the session's control API on 127.0.0.1:4071. Nothing
played, nothing was followed or unfollowed.

| File | Request |
| --- | --- |
| `search-show.pb` | `/searchview/v3/search` for `lex fridman` with `entity_types=show`, ten hits |
| `search-episode.pb` | the same search with `entity_types=audio_episode`, ten hits |
| `show.pb` | Mercury `hm://metadata/4/show/<id>` for The Lex Fridman Podcast |
| `episode.pb` | Mercury `hm://metadata/4/episode/<id>` for its episode #507 |
| `followed-shows.pb` | `POST /collection/v2/paging` for the user's `show` set |

What was changed before they were kept:

- `episode.pb`: the account's country in field 102 is `ZZ`.
- `followed-shows.pb`: the owner's shows are replaced by public shows from `search-show.pb`, the
  times are rounded and the sync token is `1700000000000`. The shape (items with a URI and an
  added-at time, no next-page token) is as captured.

The search and metadata answers are public catalogue data and are kept as captured.
