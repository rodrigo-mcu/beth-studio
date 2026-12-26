// Demonstração: sem arquivos do PC, sem pdf.js.
export function openPdf(_url: string): Promise<never> {
  return Promise.reject(new Error("Não disponível na demonstração."));
}
