# TODO

## Planned
- Pinned messages: an unpin shows the next pin only when it is already loaded; the server is not asked for the one before. Telegram bot mode has no banner at opening (a bot cannot search); the live updates still show.
- Discord: threads and forums (listing then sending), voice channels and categories, resolving a nickname (`/query @name`, `/join`), `/whois`, contact book, read receipts, stickers, location cards.
- Discord: bot buttons and components, polls, slash commands of applications (Telegram only so far; arikawa reads neither the poll field nor interaction events).
- `/set lang`: the “seen <date>” presence keeps the previous language until the next event (accepted ceiling).
- Telegram: "delete the chat" on a basic group could also leave it, as the official apps do.
- IRC: retry a first connection that fails, and back off between reconnections.
- Drawing: send only the rows that changed since the last frame (frames are already atomic and unchanged ones skipped).
- WhatsApp: whatsmeow needs a SQL store (pure-Go SQLite, or a store of our own) — to decide before it starts.
- IRC: a taken nick prints its 433 line again each time the client tries to take it back (every few minutes).
- IRC: the modes of a WHOIS and the setter of a topic (333) are not shown.
- `/discord` and `/telegram` say "disconnected, reconnecting…" before the first connection, the Discord QR included.
- Hooks: a local clock running fast skips every hook (the age of a message is the server date against the local clock).
