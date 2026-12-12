/**
 * Shared formatting helpers. These are pure functions with module-level
 * defaults set by `configureFormatters()` (called by the app's
 * `applyClientConfig()`). No component should hand-roll Intl formatting.
 */

export type FormattingConfig = {
  locale?: string
  currency?: string
  timeZone?: string
}

const defaults: Required<FormattingConfig> = {
  locale: "en-US",
  currency: "USD",
  timeZone: "UTC",
}

export function configureFormatters(config: FormattingConfig = {}) {
  defaults.locale = config.locale ?? defaults.locale
  defaults.currency = config.currency ?? defaults.currency
  defaults.timeZone = config.timeZone ?? defaults.timeZone
}

export function getFormatLocale() {
  return defaults.locale
}

export function getFormatCurrency() {
  return defaults.currency
}

export function getFormatTimeZone() {
  return defaults.timeZone
}

function hasValue(value: unknown): value is string | number | Date {
  return value !== null && value !== undefined && value !== ""
}

function toDate(value: string | number | Date | null | undefined): Date | null {
  if (!hasValue(value)) return null
  const date = value instanceof Date ? value : new Date(value)
  return Number.isNaN(date.getTime()) ? null : date
}

function toNumber(value: string | number | null | undefined): number | null {
  if (!hasValue(value)) return null
  const number = typeof value === "number" ? value : Number(value)
  return Number.isFinite(number) ? number : null
}

/* -------------------------------------------------------------------------- */
/* Numbers                                                                    */
/* -------------------------------------------------------------------------- */

export function createNumberFormatter(
  options: Intl.NumberFormatOptions = {},
  locale: string = defaults.locale,
) {
  return new Intl.NumberFormat(locale, options)
}

export function formatNumber(
  value: string | number | null | undefined,
  options: Intl.NumberFormatOptions = {},
  locale: string = defaults.locale,
) {
  const number = toNumber(value)
  return number === null ? "—" : new Intl.NumberFormat(locale, options).format(number)
}

export function formatCurrency(
  value: string | number | null | undefined,
  options: {
    currency?: string
    locale?: string
    compact?: boolean
    decimals?: number
  } = {},
) {
  const number = toNumber(value)
  if (number === null) return "—"
  const currency = options.currency ?? defaults.currency
  return new Intl.NumberFormat(options.locale ?? defaults.locale, {
    style: "currency",
    currency,
    notation: options.compact ? "compact" : "standard",
    maximumFractionDigits: options.decimals ?? (options.compact ? 1 : 2),
    minimumFractionDigits: options.decimals ?? (options.compact ? 0 : 2),
  }).format(number)
}

export function formatCompactNumber(
  value: string | number | null | undefined,
  locale: string = defaults.locale,
) {
  return formatNumber(value, { notation: "compact", maximumFractionDigits: 1 }, locale)
}

export function formatCompactCurrency(
  value: string | number | null | undefined,
  currency?: string,
) {
  return formatCurrency(value, { currency, compact: true })
}

export function formatPercent(
  value: string | number | null | undefined,
  decimals = 1,
  locale: string = defaults.locale,
) {
  const number = toNumber(value)
  return number === null
    ? "—"
    : new Intl.NumberFormat(locale, {
        style: "percent",
        minimumFractionDigits: decimals,
        maximumFractionDigits: decimals,
      }).format(number / 100)
}

export function formatPercentageChange(
  value: string | number | null | undefined,
  decimals = 1,
) {
  const number = toNumber(value)
  if (number === null) return "—"
  const sign = number > 0 ? "+" : ""
  return `${sign}${formatPercent(number, decimals)}`
}

export function formatOrdinal(value: string | number | null | undefined) {
  const number = toNumber(value)
  if (number === null) return "—"
  const rounded = Math.trunc(number)
  const mod100 = rounded % 100
  const suffix =
    mod100 >= 11 && mod100 <= 13
      ? "th"
      : rounded % 10 === 1
        ? "st"
        : rounded % 10 === 2
          ? "nd"
          : rounded % 10 === 3
            ? "rd"
            : "th"
  return `${formatNumber(rounded)}${suffix}`
}

/* -------------------------------------------------------------------------- */
/* Dates and time                                                             */
/* -------------------------------------------------------------------------- */

export function formatDate(
  value: string | number | Date | null | undefined,
  options: Intl.DateTimeFormatOptions = { dateStyle: "medium" },
  locale: string = defaults.locale,
) {
  const date = toDate(value)
  if (!date) return value === null || value === undefined ? "—" : String(value)
  return new Intl.DateTimeFormat(locale, { ...options, timeZone: options.timeZone ?? defaults.timeZone }).format(date)
}

export function formatDateTime(
  value: string | number | Date | null | undefined,
  options: Intl.DateTimeFormatOptions = { dateStyle: "medium", timeStyle: "short" },
  locale: string = defaults.locale,
) {
  const date = toDate(value)
  if (!date) return value === null || value === undefined ? "—" : String(value)
  return new Intl.DateTimeFormat(locale, { ...options, timeZone: options.timeZone ?? defaults.timeZone }).format(date)
}

export function formatTime(
  value: string | number | Date | null | undefined,
  options: Intl.DateTimeFormatOptions = { timeStyle: "short" },
  locale: string = defaults.locale,
) {
  return formatDateTime(value, options, locale)
}

export function formatRelativeTime(
  value: string | number | Date | null | undefined,
  now: Date = new Date(),
  locale: string = defaults.locale,
) {
  const date = toDate(value)
  if (!date) return "—"
  const seconds = Math.round((date.getTime() - now.getTime()) / 1000)
  const formatter = new Intl.RelativeTimeFormat(locale, { numeric: "auto", style: "long" })
  const units: Array<[Intl.RelativeTimeFormatUnit, number]> = [
    ["year", 31536000],
    ["month", 2592000],
    ["week", 604800],
    ["day", 86400],
    ["hour", 3600],
    ["minute", 60],
    ["second", 1],
  ]
  for (const [unit, size] of units) {
    if (Math.abs(seconds) >= size || unit === "second") {
      return formatter.format(Math.round(seconds / size), unit)
    }
  }
  return formatter.format(0, "second")
}

export function formatTimeAgo(
  value: string | number | Date | null | undefined,
  locale: string = defaults.locale,
) {
  return formatRelativeTime(value, new Date(), locale)
}

export function formatRelativeDate(
  value: string | number | Date | null | undefined,
  now: Date = new Date(),
) {
  const date = toDate(value)
  if (!date) return "—"
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()
  const day = new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime()
  const diff = Math.round((start - day) / 86400000)
  if (diff === 0) return "Today"
  if (diff === 1) return "Yesterday"
  if (diff === -1) return "Tomorrow"
  return formatDate(date)
}

export function formatDuration(milliseconds: number) {
  if (!Number.isFinite(milliseconds) || milliseconds < 0) return "—"
  const totalSeconds = Math.floor(milliseconds / 1000)
  const hours = Math.floor(totalSeconds / 3600)
  const minutes = Math.floor((totalSeconds % 3600) / 60)
  const seconds = totalSeconds % 60
  if (hours > 0) return `${hours}h ${minutes}m`
  if (minutes > 0) return `${minutes}m ${seconds}s`
  return `${seconds}s`
}

export function formatDateRange(
  start: string | number | Date | null | undefined,
  end: string | number | Date | null | undefined,
) {
  const from = toDate(start)
  const to = toDate(end)
  if (!from || !to) return "—"
  return `${formatDate(from, { month: "short", day: "numeric" })} – ${formatDate(to)}`
}

/* -------------------------------------------------------------------------- */
/* Size and rate                                                              */
/* -------------------------------------------------------------------------- */

export function formatFileSize(bytes: number | null | undefined, decimals = 1) {
  if (!hasValue(bytes)) return "—"
  if (bytes < 0) return "—"
  const units = ["B", "KB", "MB", "GB", "TB", "PB"] as const
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit += 1
  }
  const digits = unit === 0 ? 0 : decimals
  return `${value.toFixed(digits)} ${units[unit]}`
}

export function formatDataRate(bytesPerSecond: number | null | undefined) {
  return `${formatFileSize(bytesPerSecond)}/s`
}

/* -------------------------------------------------------------------------- */
/* Text and identifiers                                                       */
/* -------------------------------------------------------------------------- */

export function truncate(value: string | null | undefined, max: number, suffix = "…") {
  if (!value) return ""
  if (value.length <= max) return value
  return `${value.slice(0, Math.max(0, max - suffix.length)).trimEnd()}${suffix}`
}

export function formatInitials(value: string | null | undefined, fallback = "?") {
  if (!value) return fallback
  const parts = value.trim().split(/\s+/).filter(Boolean)
  if (parts.length === 0) return fallback
  const initials = parts.length === 1 ? parts[0].slice(0, 2) : `${parts[0][0]}${parts[parts.length - 1][0]}`
  return initials.toUpperCase()
}

export function titleCase(value: string | null | undefined) {
  if (!value) return ""
  return value
    .replace(/[-_]/g, " ")
    .replace(/\s+/g, " ")
    .trim()
    .toLowerCase()
    .replace(/\b\w/g, (character) => character.toUpperCase())
}

export function pluralize(count: number, singular: string, plural?: string) {
  return count === 1 ? singular : (plural ?? `${singular}s`)
}

export function formatList(items: string[], conjunction = "and") {
  if (items.length === 0) return ""
  if (items.length === 1) return items[0]
  if (items.length === 2) return `${items[0]} ${conjunction} ${items[1]}`
  return `${items.slice(0, -1).join(", ")}, ${conjunction} ${items[items.length - 1]}`
}

export function formatSlug(value: string | null | undefined) {
  if (!value) return ""
  return value
    .toLowerCase()
    .normalize("NFKD")
    .replace(/[\u0300-\u036f]/g, "")
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
}

export function formatEmpty<T>(value: T, fallback = "N/A"): T | string {
  return value === null || value === undefined || value === "" ? fallback : value
}

export function maskEmail(email: string | null | undefined) {
  if (!email) return ""
  const [local, domain] = email.split("@")
  if (!domain) return email
  return `${local.slice(0, 1)}${"*".repeat(Math.max(local.length - 1, 1))}@${domain}`
}

export function maskIdentifier(identifier: string | number | null | undefined) {
  if (identifier === null || identifier === undefined || identifier === "") return "—"
  const value = String(identifier)
  let hash = 2166136261
  for (let index = 0; index < value.length; index += 1) {
    hash ^= value.charCodeAt(index)
    hash = Math.imul(hash, 16777619)
  }
  return (hash >>> 0).toString(36).padStart(7, "0").slice(0, 7)
}

export function maskPhone(phone: string | null | undefined) {
  if (!phone) return ""
  const digits = phone.replace(/\D/g, "")
  if (digits.length <= 3) return phone
  return `${phone.slice(0, phone.length - 3)}${"•".repeat(Math.max(digits.length - 3, 3))}${digits.slice(-3)}`
}

/* -------------------------------------------------------------------------- */
/* Phone (single entry point, re-exported from lib/phone)                     */
/* -------------------------------------------------------------------------- */

export {
  DEFAULT_PHONE_COUNTRY,
  PHONE_COUNTRIES,
  countryByCode,
  countryFromPhone,
  displayPhone,
  normalizePhone,
  phoneParts,
} from "./phone"
export type { PhoneCountry } from "./phone"
