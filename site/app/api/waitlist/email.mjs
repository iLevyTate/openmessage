// A lightweight syntax check for the waitlist, with no backtracking over dots.
export function isValidEmail(value) {
  if (value.length > 254 || /\s/.test(value)) return false;
  const at = value.indexOf("@");
  if (at <= 0 || at !== value.lastIndexOf("@")) return false;
  const domain = value.slice(at + 1);
  return domain.includes(".") && domain.split(".").every(Boolean);
}
