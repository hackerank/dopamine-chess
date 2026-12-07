You're pairing with me on Day 2 of a 7-day build of Dopamine Chess, a lightweight chess.com-style web app. I'm teaching this build as I go, so prefer conventional, explainable choices over clever ones, and give a one-line reason for each decision.

WHERE WE ARE
Day 1 is done and tagged ep1-end: one Go service on Railway serves the built React app, GET /healthz pings Postgres, GET /api/version shows the deployed commit, a wooden Board component renders a FEN piece placement with a flip button, and CI runs on every push. Read CLAUDE.md and skim the repo before you ask anything.

HOW WE WORK
1. Clarify first. Before you create or change any file, ask every question you need answered in one batch (8 at most). Don't guess names, versions or paths.
2. Then propose a plan for the phases below and wait for my approval.
3. One phase at a time. At the end of each phase: run that phase's checks and show me the output, summarise the change in 3 to 5 bullets, commit with a clear message, then STOP until I type "continue".
4. Dependencies: standard library first. Today you may add exactly one Go module, github.com/corentings/chess/v2, and nothing on the frontend. Ask before adding anything else.
5. Secrets: configuration comes only from environment variables. Never print, log or commit secrets; .env stays git-ignored.
6. Ask before every git push. If the same thing fails twice, stop and explain the root cause instead of trying a third variation.
7. No assistant attribution anywhere: no "Generated with" footers, no Co-Authored-By trailers, and no notes crediting an AI tool in commits, code, comments or docs.
8. Tests first. For each rule, write the failing test, show me it failing once, then write the code that makes it pass.

THE IDEA FOR TODAY
The rules of chess live in exactly one place: the Go server. The browser never decides whether a move is legal; it sends the game's move history and draws whatever the server answers. We use a rules library, which answers "is this move legal?", never an engine, which answers "which move is best?".

DAY 2 SCOPE

Phase 1: The rules package (server/internal/rules)
- A thin wrapper over github.com/corentings/chess/v2. No library type appears in the package's exported API, so the library stays swappable.
- One entry point: replay a list of UCI moves (e2e4, e7e8q) from the standard starting position and return the position: FEN, side to move, legal moves in UCI, the SAN of every move played, whether the side to move is in check, a status (playing, checkmate, stalemate, threefold, fifty-move, insufficient-material) and the winner on checkmate.
- An illegal or malformed move returns a typed error carrying its index and the move. A pawn move to the last rank without a piece letter is illegal.
- Threefold repetition and the fifty-move rule end the game automatically; nobody has to claim them.
- Table-driven tests, written first: castling on both sides; castling refused out of, through and into check, and after the king or that rook has moved; en passant only on the move right after the double step; promotion to each of queen, rook, bishop and knight; Fool's Mate and Scholar's Mate; Sam Loyd's ten-move stalemate; threefold repetition; the fifty-move rule; insufficient material (king against king, king and bishop against king). Tests that need a specific position may start from a FEN through an unexported helper.
Checks: show me the failing run first, then go vet ./... and go test ./... passing.

Phase 2: The endpoint
- POST /api/position with JSON {"moves": ["e2e4", "e7e5"]}, at most 600 moves, request body capped at 16 KB.
- 200 returns {"fen", "turn", "legalMoves", "san", "check", "status", "winner"}.
- 400 returns {"error", "index", "move"} for an illegal or malformed move, and a plain 400 for bad JSON or too many moves. Bad input never causes a 500.
- Stateless: no database, no session. Every request replays the history it was given, which is what lets us detect threefold repetition.
- Handler tests: an empty list returns the start position with 20 legal moves; a legal sequence; an illegal move reports the right index; malformed JSON; an oversized list.
Checks: go test ./..., then curl the running server for the start position, Scholar's Mate (checkmate, winner white) and one illegal move (400 with its index).

Phase 3: The playable board
- Keep the Day 1 Board and the wood theme. Turn the Day 1 page into a pass-and-play game screen whose only state is the list of UCI moves; it renders whatever POST /api/position returns.
- Moving: click a piece of the side to move, then click a target; or drag it with pointer events so mouse and touch both work. Only moves in the server's legal list are allowed; anything else snaps back.
- Highlights: the selected square, its legal targets (a dot for a quiet move, a ring for a capture), the last move's two squares, and the king when it's in check, all readable on both wood colours.
- Promotion: when a pawn reaches the last rank, show a picker with queen, rook, bishop and knight in the mover's colour. Cancelling leaves the pawn where it was.
- Optimistic update: move the piece at once, then replace the board with the server's answer, whose FEN fixes castling rooks and en passant captures. If the server says no, revert and show a short message.
- A numbered SAN move list (1. e4 e5 2. Nf3 ...), a "Take back" button that drops the last move, a "New game" button, and a game-over banner naming the result, such as "Checkmate. White wins." or "Draw by threefold repetition."
- The flip button keeps working.
Checks: the type check and npm run build pass. Then give me a short manual test script for the DONE WHEN list.

Phase 4: Ship
- Push after I approve, confirm CI is green and Railway has deployed, then play Scholar's Mate on the live URL.
- Add today's lesson to CLAUDE.md in one line.
- Tag ep2-end and push the tag after I approve.

DONE WHEN
- Scholar's Mate (1.e4 e5 2.Bc4 Nc6 3.Qh5 Nf6 4.Qxf7#) ends with "Checkmate. White wins." and Fool's Mate (1.f3 e5 2.g4 Qh4#) with "Checkmate. Black wins."
- Castling works on both sides and is refused out of, through and into check.
- After 1.e4 a6 2.e5 d5, 3.exd6 is legal; one move later it isn't.
- 1.h4 g5 2.hxg5 h6 3.gxh6 Bg7 4.hxg7 e6 5.gxh8 opens the promotion picker, and the move list shows gxh8=Q.
- Sam Loyd's line (1.e3 a5 2.Qh5 Ra6 3.Qxa5 h5 4.h4 Rah6 5.Qxc7 f6 6.Qxd7+ Kf7 7.Qxb7 Qd3 8.Qxb8 Qh7 9.Qxc8 Kg6 10.Qe6) ends in stalemate.
- 1.Nf3 Nf6 2.Ng1 Ng8 3.Nf3 Nf6 4.Ng1 Ng8 ends in a draw by threefold repetition.
- An illegal move sent with curl returns 400 with its index.
- go test ./... passes, CI is green, and a full game plays on the live URL.

OUT OF SCOPE TODAY
Accounts, saving games to the database, bots, chess clocks, sounds, animations beyond the piece moving, premoves, keyboard move entry, engine analysis, opening names, WebSockets.

Start by reading CLAUDE.md, then ask your questions.
