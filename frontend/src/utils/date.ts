const dateFormatter = new Intl.DateTimeFormat(undefined, {
  year: 'numeric',
  month: 'short',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
})

/** Formats a UTC ISO timestamp string into the user's local date and time. */
export function formatLocalDateTime(isoUtc: string): string {
  const parsed = new Date(isoUtc)
  if (Number.isNaN(parsed.getTime())) {
    return isoUtc
  }
  return dateFormatter.format(parsed)
}
