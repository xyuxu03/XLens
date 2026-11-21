/**
 * CSV cell encoding with spreadsheet-formula neutralization.
 *
 * Double-quoting a cell is not enough: Excel and other spreadsheet apps
 * interpret a quoted cell whose content starts with = + - @ or a tab/newline
 * as a formula. Asset values and scan attributes can come from scanned
 * sites, not just trusted operator input, so an attacker-controlled value
 * like =HYPERLINK(...) could trigger external requests or data exfiltration
 * when a user opens an exported CSV in a spreadsheet.
 *
 * csvCell quotes the value and prefixes a leading single quote for any
 * value that starts with a formula trigger character, so spreadsheets
 * render it as text. Control characters (tab, newline, CR) are also
 * neutralized because they can break out of a quoted cell in some parsers.
 */
const FORMULA_TRIGGERS = new Set(['=', '+', '-', '@', '\t', '\r', '\n']);

export function csvCell(value: unknown): string {
  let s = String(value ?? '');
  // Prefix formula-triggering leading characters with a single quote so
  // the cell is interpreted as text. The single quote is stripped by
  // spreadsheet apps on display (it is the standard "force text" prefix).
  if (s.length > 0 && FORMULA_TRIGGERS.has(s[0])) {
    s = `'${s}`;
  }
  // Remove embedded control characters that could break the quoting.
  s = s.replace(/[\t\r\n]/g, ' ');
  // Double-quote and escape embedded double quotes.
  return `"${s.replace(/"/g, '""')}"`;
}

/**
 * csvRow joins an array of values into a CSV row using csvCell encoding.
 */
export function csvRow(values: unknown[]): string {
  return values.map(csvCell).join(',');
}
