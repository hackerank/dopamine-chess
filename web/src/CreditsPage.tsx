interface Credit {
  name: string
  version: string
  licence: string
  source: string
  note?: string
}

// Every engine, network and asset the app ships, with the exact version in the image.
const CREDITS: Credit[] = [
  {
    name: 'Stockfish',
    version: '19 (official x86-64 universal binary)',
    licence: 'GPL-3.0',
    source: 'https://github.com/official-stockfish/Stockfish',
  },
  {
    name: 'Maia Chess weights',
    version: 'maia-chess v1.0: maia-1100, 1300, 1500, 1700, 1900',
    licence: 'GPL-3.0',
    source: 'https://github.com/CSSLab/maia-chess',
    note: 'By the CSSLab at the University of Toronto; run by lc0.',
  },
  {
    name: 'Leela Chess Zero (lc0)',
    version: 'v0.32.1, built from source with the BLAS backend',
    licence: 'GPL-3.0 or later',
    source: 'https://github.com/LeelaChessZero/lc0',
  },
  {
    name: 'Leela network T1-256x10-distilled',
    version: 't1-256x10-distilled-swa-2432500',
    licence: 'No licence stated by its publisher',
    source: 'https://lczero.org/play/networks/bestnets/',
    note: 'Published by the Leela Chess Zero project.',
  },
  {
    name: 'Arasan',
    version: '26.1, built from source (avx2), network arasanv8-20261005',
    licence: 'MIT',
    source: 'https://github.com/jdart1/arasan-chess',
  },
  {
    name: 'GNU Chess',
    version: '6.2.9 (Debian package 6.2.9-0.1)',
    licence: 'GPL-3.0 or later',
    source: 'https://www.gnu.org/software/chess/',
  },
  {
    name: 'Chess pieces (Cburnett set)',
    version: 'Twelve SVGs by Colin M. L. Burnett',
    licence: 'BSD',
    source: 'https://commons.wikimedia.org/wiki/Category:SVG_chess_pieces',
  },
]

/** Credits: who made the engines, networks and pieces, and under what licence. */
export function CreditsPage() {
  return (
    <main className="page credits-page">
      <h1>Credits</h1>
      <p className="page-note">
        The engines run as separate programs inside our server; each licence file sits beside its engine in the
        image.
      </p>
      <table className="credits">
        <thead>
          <tr>
            <th scope="col">Work</th>
            <th scope="col">Version</th>
            <th scope="col">Licence</th>
          </tr>
        </thead>
        <tbody>
          {CREDITS.map((c) => (
            <tr key={c.name}>
              <th scope="row">
                <a href={c.source} target="_blank" rel="noreferrer">
                  {c.name}
                </a>
                {c.note && <span className="credit-note">{c.note}</span>}
              </th>
              <td>{c.version}</td>
              <td>{c.licence}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </main>
  )
}
