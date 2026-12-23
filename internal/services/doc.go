// Package services talks to YouTube and to the programs gophertube drives.
//
// Searching and thumbnails (ytscrape.go, playlist.go, channel.go, suggest.go)
// read YouTube's own pages. Playing a video is faster than yt-dlp alone could
// make it, for three reasons that the other files carry out:
//
//   - innertube.go and lookup.go ask YouTube's player API for a video's streams
//     directly, answering mpv's call to yt-dlp in a fraction of a second, and
//     prefetch.go does so ahead of time for the videos the user rests on.
//   - relay.go runs a loopback HTTP server that mpv fetches the streams from.
//     YouTube serves open-ended range requests, which is what mpv sends, at a
//     fraction of the speed of bounded ones, so the relay fetches the stream in
//     bounded pieces, several at once, and gives them to mpv in order.
//   - warm.go and alternative.go keep the next quality's start ready, and
//     carry on from yt-dlp's addresses when the player API's stop working.
package services
