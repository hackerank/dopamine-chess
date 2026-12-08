import { useId } from 'react'
import { COUNTRY_CODES, looksLikeLocalPhone } from './countries.ts'

interface IdentifierFieldProps {
  value: string
  onChange: (value: string) => void
  countryCode: string
  onCountryCodeChange: (code: string) => void
}

/**
 * One field for an email or a mobile number. The country-code picker appears
 * only while the input looks like a local phone number; the server makes the
 * final decision about what the input is.
 */
export function IdentifierField({ value, onChange, countryCode, onCountryCodeChange }: IdentifierFieldProps) {
  const id = useId()
  const showPicker = looksLikeLocalPhone(value)

  return (
    <div className="form-field">
      <label htmlFor={id}>Email or mobile number</label>
      <div className="identifier-row">
        {showPicker && (
          <select
            aria-label="Country code"
            value={countryCode}
            onChange={(e) => onCountryCodeChange(e.target.value)}
          >
            {COUNTRY_CODES.map((c) => (
              <option key={c.code} value={c.code}>
                {c.code} {c.name}
              </option>
            ))}
          </select>
        )}
        <input
          id={id}
          type="text"
          inputMode="email"
          autoComplete="username"
          autoCapitalize="none"
          spellCheck={false}
          required
          value={value}
          onChange={(e) => onChange(e.target.value)}
        />
      </div>
    </div>
  )
}
