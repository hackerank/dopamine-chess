// Country codes offered next to a phone number. A number typed with its own
// "+" skips the picker, so anyone outside this list can still sign up.
export const COUNTRY_CODES: { code: string; name: string }[] = [
  { code: '+91', name: 'India' },
  { code: '+1', name: 'United States / Canada' },
  { code: '+44', name: 'United Kingdom' },
  { code: '+61', name: 'Australia' },
  { code: '+971', name: 'United Arab Emirates' },
  { code: '+65', name: 'Singapore' },
  { code: '+49', name: 'Germany' },
  { code: '+33', name: 'France' },
  { code: '+81', name: 'Japan' },
  { code: '+86', name: 'China' },
  { code: '+880', name: 'Bangladesh' },
  { code: '+92', name: 'Pakistan' },
  { code: '+94', name: 'Sri Lanka' },
  { code: '+977', name: 'Nepal' },
  { code: '+27', name: 'South Africa' },
  { code: '+234', name: 'Nigeria' },
  { code: '+55', name: 'Brazil' },
]

export const DEFAULT_COUNTRY_CODE = '+91'

/**
 * True when the input looks like a local phone number: digits and the
 * separators people type, with no "+" (a "+" number already has its code).
 */
export function looksLikeLocalPhone(input: string): boolean {
  const value = input.trim()
  return /^[0-9 .()-]+$/.test(value) && /[0-9]/.test(value)
}
