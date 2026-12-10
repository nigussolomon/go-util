export type PhoneCountry = {
  code: string
  name: string
  short: string
  dial: string
  flag: string
}

// A pragmatic list of common destinations. Add entries here when a new
// country is needed — every phone control shares this source of truth.
export const PHONE_COUNTRIES: PhoneCountry[] = [
  { code: "ET", name: "Ethiopia", short: "ET", dial: "+251", flag: "🇪🇹" },
  { code: "US", name: "United States", short: "US", dial: "+1", flag: "🇺🇸" },
  { code: "CA", name: "Canada", short: "CA", dial: "+1", flag: "🇨🇦" },
  { code: "GB", name: "United Kingdom", short: "GB", dial: "+44", flag: "🇬🇧" },
  { code: "KE", name: "Kenya", short: "KE", dial: "+254", flag: "🇰🇪" },
  { code: "NG", name: "Nigeria", short: "NG", dial: "+234", flag: "🇳🇬" },
  { code: "ZA", name: "South Africa", short: "ZA", dial: "+27", flag: "🇿🇦" },
  { code: "EG", name: "Egypt", short: "EG", dial: "+20", flag: "🇪🇬" },
  { code: "MA", name: "Morocco", short: "MA", dial: "+212", flag: "🇲🇦" },
  { code: "DE", name: "Germany", short: "DE", dial: "+49", flag: "🇩🇪" },
  { code: "FR", name: "France", short: "FR", dial: "+33", flag: "🇫🇷" },
  { code: "IT", name: "Italy", short: "IT", dial: "+39", flag: "🇮🇹" },
  { code: "ES", name: "Spain", short: "ES", dial: "+34", flag: "🇪🇸" },
  { code: "IN", name: "India", short: "IN", dial: "+91", flag: "🇮🇳" },
  { code: "CN", name: "China", short: "CN", dial: "+86", flag: "🇨🇳" },
  { code: "JP", name: "Japan", short: "JP", dial: "+81", flag: "🇯🇵" },
  { code: "AU", name: "Australia", short: "AU", dial: "+61", flag: "🇦🇺" },
  { code: "BR", name: "Brazil", short: "BR", dial: "+55", flag: "🇧🇷" },
  { code: "AE", name: "United Arab Emirates", short: "AE", dial: "+971", flag: "🇦🇪" },
  { code: "SA", name: "Saudi Arabia", short: "SA", dial: "+966", flag: "🇸🇦" },
]

export const DEFAULT_PHONE_COUNTRY = "ET"

export function countryByCode(code?: string) {
  return PHONE_COUNTRIES.find((item) => item.code === code)
}

function longestDial(digits: string) {
  return PHONE_COUNTRIES.map((item) => item.dial.slice(1))
    .filter((dial) => digits.startsWith(dial))
    .sort((a, b) => b.length - a.length)[0]
}

export function countryFromPhone(value: string): PhoneCountry {
  const digits = value.replace(/[^\d]/g, "")
  const dial = longestDial(digits)
  return (
    PHONE_COUNTRIES.find((item) => item.dial === `+${dial}`) ??
    countryByCode(DEFAULT_PHONE_COUNTRY)!
  )
}

/** Turn arbitrary input into a normalized E.164-style number. */
export function normalizePhone(
  raw: string,
  defaultCountry: string = DEFAULT_PHONE_COUNTRY,
) {
  const trimmed = raw.trim()
  if (!trimmed) return ""

  const defaultDial = countryByCode(defaultCountry)?.dial ?? "+251"
  const digits = trimmed.replace(/[^\d]/g, "")
  if (!digits) return ""

  const hasPlus = trimmed.startsWith("+")
  const matched = longestDial(digits)
  if (hasPlus && matched) return `+${digits}`

  const defaultDigits = defaultDial.slice(1)
  if (digits.startsWith(defaultDigits) && digits.length > defaultDigits.length) {
    return `+${digits}`
  }

  return `${defaultDial}${digits.startsWith("0") ? digits.slice(1) : digits}`
}

/** Split a value into dial code and national digits for a phone control. */
export function phoneParts(
  value: string,
  defaultCountry: string = DEFAULT_PHONE_COUNTRY,
) {
  const full = normalizePhone(value, defaultCountry)
  const country = countryFromPhone(full)
  const dial = country.dial
  const national = full.startsWith(dial) ? full.slice(dial.length) : full
  return { full, country, dial, national }
}

/** Display form: "+251 91 234 56 78". */
export function displayPhone(
  value: string,
  defaultCountry: string = DEFAULT_PHONE_COUNTRY,
) {
  const { dial, national } = phoneParts(value, defaultCountry)
  if (!national) return ""
  const groups = national.match(/.{1,3}/g) ?? [national]
  return `${dial} ${groups.join(" ")}`
}
