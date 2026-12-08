// Where to go after logging in. The value comes from the URL (?next=...), so
// anyone can craft it: only accept a path on this site, never a full URL.

/**
 * Returns next if it is a same-site path such as "/settings" or "/#e2e4",
 * otherwise "/". Rejected on purpose:
 * - "https://evil.example" and "javascript:..." (not a path);
 * - "//evil.example" (a protocol-relative URL: another site);
 * - "/\evil.example" (browsers treat a backslash like a slash);
 * - anything with control characters, which browsers strip, turning a
 *   harmless-looking value into one of the above.
 */
export function safeNext(next: string | null): string {
  if (!next || !next.startsWith('/')) return '/'
  if (next.startsWith('//') || next.startsWith('/\\')) return '/'
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f\u007f]/.test(next)) return '/'
  return next
}

/** The login URL that brings the visitor back to `here` afterwards. */
export function loginUrl(here: string): string {
  return `/login?next=${encodeURIComponent(here)}`
}
