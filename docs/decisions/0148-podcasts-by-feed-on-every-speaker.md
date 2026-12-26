# 0148. Podcasts come from their own feeds, and every speaker keeps the household's

Status: accepted — 2026-12-24

## Context

A podcast is an open thing: a feed on its maker's server, with an address per episode. Bose's
software had none of its own, and TuneIn's hold on shows is partial. An owner expects to follow a
show, to go on in the kitchen where the bedroom stopped, and to press a preset key for today's
episode without a phone.

No speaker is the household's master ([ADR 0029](0029-speaker-side-timers-and-household-prefs.md)),
and any of them may be off. A feed is written by a stranger, and some run to 8 MiB with every
episode since the first.

## Decision

*Podcasts* is a source of its own in the menu. The page searches shows in Apple's public podcast
search, which needs no account, in the country of the page's language. From there on only the
show's feed counts: it is the show's identity, and the speaker reads it itself.

**Reading a feed.** The speaker parses it as a stream and keeps the newest 30 episodes. It stops
after 2 MiB of a feed that starts with its newest episode, and after 9 MiB of one that ends with
it. Feeds and episodes come from the public internet only, checked on every redirect, so a feed
cannot point the speaker at something on the home network.

**Playing.** An episode plays as a file on the `UPNP` source, which already has pause, seek and a
position; now playing names the show's feed and the episode in `podcast`, also while the speaker
looks the episode up and after it failed. Next and previous, on the page and on the remote, are 30
seconds ahead and 15 back; near the end, ahead stops just before it. An episode asked for again
while it plays goes on from where it is.

A podcast that does not start is seldom the speaker's fault, so the API tells the causes apart: a
feed whose server failed or did not answer is `feed_failed` (502), an episode the feed no longer has
is a 404, and the page says each in its own words.

**On a preset or an alarm** a show is an item with source `PODCAST` and location
`<pick>:<feed>`. The pick is `new` (the newest episode not heard yet), `resume` (where you were)
or `latest` (always the newest). The speaker chooses the episode when the key is pressed. The page
asks for the pick wherever a show goes on a preset, also when a preset is held while an episode
plays: the show is stored, never the episode's file. The favorite holds no podcast. An alarm
(ADR 0147) plays `new`.

**What is remembered.** `podcasts.json` holds the shows followed (at most 50) and how far each
episode was heard (the last 200). A place is written on pause, on stop, when something else
starts, and every 10 minutes while playing, to spare the flash. Every speaker holds all of it.
After a change a speaker trades its state with each verified speaker on the network, and per show
and per episode the newest change wins; an unfollowed show is kept as gone, so that a speaker that
was off does not bring it back. An unfollowed show takes along, on every speaker, the places in its
episodes left before the unfollow and every marker that one was heard, unless a preset, an alarm or
a scene of that speaker starts the show: a pick goes by what was heard. Once its gone record is
dropped, after 50 later unfollows, what another speaker still keeps of it may come back.

A feed that names a new address (`itunes:new-feed-url`) is followed there once that address
answers with a podcast: the old address stays as a gone show that says where it moved, so every
speaker goes over too, and the places and heard markers go along. Presets, alarms and scenes keep
the old address and are read at the new one; once the gone record is dropped they read the old
address again.

Alternatives that lost:

- TuneIn's podcasts: not every show, and no place in an episode to come back to.
- A podcast directory that wants a key: a key in open source is everyone's.
- The search on the speaker: the page is on the internet already, and the speaker needs only the
  feed.
- One speaker that keeps the list: it may be off (ADR 0029).
- A source `PODCAST` in the player too: a second copy of pause, seek and position.

## Consequences

- Searching needs internet on the phone or computer; following, playing and presets need it only
  on the speaker.
- Clocks decide which change is newest. A speaker does not take a change from more than a day
  ahead.
- Up to 10 minutes of a place are lost when the power goes while an episode plays.
- An episode older than the newest 30 cannot be picked.
- Speakers on an older SoundTap play no podcasts and are skipped when the others trade.
- Podcasts in Spotify are Spotify's: they have no feed, and belong under *Spotify*.

## Code

- `app/internal/podcasts`: `parseFeed`, `Store.Merge`, `choose` and `Service`.
- `app/internal/speakerstate/podcast.go`: the preset key, the start and the place left.
- `app/internal/player/podcast.go`: the episode's address, on the public internet only.
- `app/internal/web/podcasts.go` and `podcasts_sync.go`: the API and the trade between speakers.
- `app/frontend/src/components/organisms/Podcasts`: the pages.
