You're pairing with me on Day 4 of a 7-day build of Dopamine Chess, a lightweight chess.com-style web app. I'm teaching this build as I go, so prefer conventional, explainable choices over clever ones, and give a one-line reason for each decision.

WHERE WE ARE
Days 1 to 3 are done and tagged ep1-end, ep2-end and ep3-end. One Go service on Railway serves the React app and the API from one origin, with Railway Postgres behind it and migrations that run at startup. server/internal/rules replays a UCI move list and returns the position, the legal moves and the result. Players sign up with an email or a mobile number, get a handle, and stay logged in with a server-side session. The users table already has an is_bot column, and bot accounts can never log in. Read CLAUDE.md and skim the repo before you ask anything.

HOW WE WORK
1. Clarify first. Before you create or change any file, ask every question you need answered in one batch (8 at most). Don't guess names, versions or paths.
2. Then propose a plan for the phases below and wait for my approval.
3. One phase at a time. At the end of each phase: run that phase's checks and show me the output, summarise the change in 3 to 5 bullets, commit with a clear message, then STOP until I type "continue".
4. Dependencies: standard library first. Today you may add exactly one Go module, github.com/anthropics/anthropic-sdk-go, and nothing on the frontend. Ask before adding anything else.
5. Secrets: configuration comes only from environment variables. Never print, log or commit secrets, and ANTHROPIC_API_KEY never reaches the browser. .env stays git-ignored.
6. Ask before every git push. If the same thing fails twice, stop and explain the root cause instead of trying a third variation.
7. No assistant attribution anywhere: no "Generated with" footers, no Co-Authored-By trailers, and no notes crediting an AI tool in commits, code, comments or docs.
8. Tests first. For each rule, write the failing test, show me it failing once, then write the code that makes it pass. Tests and CI never call the real API; they use a fake bot.
9. Security choices out loud. Whenever you make one (who may see or move in a game, limits, what reaches the model, what we log), name it in your phase summary with a one-line reason. Use parameterised queries only; never build SQL from strings.

THE IDEA FOR TODAY
An LLM is not a chess engine. It predicts text and never searches positions, so left alone it will sometimes name an illegal move. We treat its answer like untrusted user input: the server offers only the legal moves, a strict tool schema forces the answer into that list, our rules package checks it again, and if anything goes wrong a random legal move is played instead. A game never stalls.

DAY 4 SCOPE

Phase 1: The bot player (server/internal/bots)
- An interface the game code calls, with two implementations: the real client and a fake for tests.
- The real client calls the Messages API through the official Go SDK, with the model from BOT_MODEL (default claude-haiku-5-5).
- Three styles: an all-out attacker, a cautious defender and a chatty coach. Each style's system prompt lives in Go code in this package, so it's versioned and easy to tweak.
- The user message holds the FEN, the moves so far in SAN, the side to move and the legal moves in UCI. It's built only from server data: nothing a player types reaches the model.
- One tool, play_move, with strict: true and tool_choice forcing it. It takes move (an enum of exactly the legal UCI moves) and remark (one short sentence in character). Ask for a remark, never for the model's reasoning. Keep max_tokens around 200.
- Compare the returned move case-insensitively and check it again with the rules package. Treat the remark as untrusted text and trim it to 140 characters on the server (strict schemas don't support maxLength).
- Failure path: any error, timeout, refusal or reply without a valid play_move call is a failed attempt. Allow 10 seconds per attempt and one retry, then play a random legal move and record it as a fallback. The SDK retries some errors twice by default; turn that off so our one retry is the only one and the time budget stays predictable.
- The whole budget, retry included, must fit inside the HTTP server's write timeout. Adjust whichever needs it and tell me.
- Log every call as one structured line: game, ply, model, latency, input and output tokens, outcome. Never log the key.
- Kill switch: BOTS_ENABLED defaults to false, and while it's false, bots play random legal moves without calling the API. While it's true, ANTHROPIC_API_KEY is required, and the server exits at startup with a clear message if it's missing.
- Tests with the fake: a legal answer, an answer in the wrong letter case, an illegal answer, a timeout and an API error, each ending in a legal move.
Checks: go test ./..., then cmd/botdemo, a small command that asks the real bot for one move from the start position and prints the move, remark, latency and tokens.

Phase 2: The free-text demo
- cmd/botdemo grows into the video's hook: the bot plays one side and random legal moves play the other, for a given number of plies.
- -mode=strict uses the Phase 1 client. -mode=freetext sends the same prompt without the tool and parses a move out of the reply, and -list=false also removes the legal moves from the prompt. In free-text mode, count every illegal or unreadable answer, allow three attempts per ply, then play a random move.
- At the end it prints one row per ply and a summary: illegal or unreadable answers, fallbacks, median latency and total tokens.
Checks: run freetext with -list=false, freetext with the list, and strict, 40 plies each, and show me the three summaries side by side.

Phase 3: Games in the database
- Migration 0002 creates:
  - games: id, white_id and black_id (users), status (playing, checkmate, stalemate, threefold, fifty-move, insufficient-material, resigned), result (1-0, 0-1, 1/2-1/2 or null), created_at, updated_at.
  - moves: game_id, ply, uci, san, played_by (human, bot or fallback), remark, latency_ms, input_tokens, output_tokens, created_at. The primary key is (game_id, ply), so the same ply can never be written twice.
  - The three bots: users rows with is_bot true and no email, phone or password, plus a bots table (user_id, style, description). Ask me for their handles.
- A game's moves are its source of truth: its position always comes from replaying them through server/internal/rules.
Checks: start the server twice and show the second start applies nothing, then show the seeded bots in psql.

Phase 4: The game API
- GET /api/bots lists the bots: handle, style and description.
- POST /api/games {botId, color} creates a game against a bot; color is white, black or random. At most 20 new bot games per player per 24 hours, counted from the games table so a restart doesn't reset it; after that, 429. While BOTS_ENABLED is false, 503 with a plain message.
- GET /api/games/{id} returns the game: players, moves in SAN, FEN, whose turn it is, status, result, the bot's last remark, and the legal moves when it's the caller's turn.
- POST /api/games/{id}/moves {ply, move}: the caller must be the player to move, the game must still be in progress, and ply must equal the current move count; otherwise 409. An illegal move gets 400. Write the move and update the game in one transaction.
- POST /api/games/{id}/bot-turn {ply} is idempotent: if it's the bot's turn at that ply, the bot moves; if that ply has already been played, return the game as it is; anything else is 409. Never hold a transaction open while waiting for the model: read, call the bot, then write in one short transaction. If another request wrote that ply first, the primary key refuses the second insert, so return the game as it is.
- POST /api/games/{id}/resign ends a game in progress, and the other side wins; once the game is over, 409.
- Every route needs a session. On every /api/games/{id} route, anyone who isn't a player in that game gets 404, not 403, so a game id reveals nothing. State-changing routes go through the Day 3 Origin check.
- Integration tests with a scripted fake bot: a short game ending in checkmate with its result saved, a stale ply (409), another player's game (404), two bot-turn calls for the same ply writing one move, the daily cap (429), BOTS_ENABLED=false, and resignation.
Checks: go test ./..., then a curl session with a cookie jar: create a game as black so the bot opens, fetch it, play a move, trigger bot-turn, resign.

Phase 5: The UI
- / becomes the Play page: a card per bot (handle, style, description) and a colour choice (white, black or random). /game/:id is the game page, and the Day 2 pass-and-play board moves to /practice. All three need sign-in, like / today.
- The game page reuses the Day 2 board, oriented to my colour. While the bot is thinking, the board is locked and a thinking indicator shows; the page calls bot-turn, then the bot's move appears with its remark beside the board, shown as plain text, never HTML. A page that loads on the bot's turn calls bot-turn itself, so a refresh never leaves a game stuck.
- A resign button that asks once to confirm, a result banner and a "New game" button. No take-backs in bot games.
Checks: the type check and npm run build pass, then give me a short manual test script for the DONE WHEN list.

Phase 6: Security review
- Review the whole diff since ep3-end as a sceptical security reviewer: authorization on every game route, races on moves and bot turns, what reaches the model and what comes back, the API key's path from the environment to the request, what we log, and the cost controls (daily cap, kill switch, timeouts). List findings by severity with file and line; fix only what I approve.
- Then help me break it on camera: open another account's game, replay a stale ply, move during the bot's turn, fire two bot-turn requests at once, and run into the daily cap.

Phase 7: Ship
- Push after I approve; CI is green; Railway deploys and runs migration 0002. Play a full game against a bot on the live URL, then show that game's median bot latency and total tokens from the moves table.
- Add today's lesson to CLAUDE.md in one line.
- Tag ep4-end and push the tag after I approve.

DONE WHEN
- The three demo summaries are on screen side by side, and the strict run has zero illegal moves.
- I can finish a full game against each bot on the live URL, and every bot move is legal.
- With the API key disabled mid-game, the bot keeps playing fallback moves and the logs say so; the board never freezes.
- Two quick clicks never play two moves, and a refresh on the bot's turn never leaves a game stuck.
- Another account gets 404 for my game.
- The daily cap and BOTS_ENABLED=false both stop new bot games.
- I can say the median bot reply time and the token count of one full game.
- go test ./... passes locally and in CI without ever calling the real API.

OUT OF SCOPE TODAY
Games against people, ratings, chess clocks, game-history pages, a different model per bot, streaming responses, friends, online status, WebSockets.

Start by reading CLAUDE.md, then ask your questions.
