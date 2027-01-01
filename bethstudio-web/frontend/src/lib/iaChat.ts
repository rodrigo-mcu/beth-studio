/** Limite em dólares digitado pela pessoa ("5", "7,50"). null = não é um valor entre 0 e 1000. */
export function parseLimit(s: string): number | null {
  const t = s.trim().replace(",", ".");
  if (!/^\d+(\.\d{1,2})?$/.test(t)) return null;
  const v = Number(t);
  return v <= 1000 ? v : null;
}
