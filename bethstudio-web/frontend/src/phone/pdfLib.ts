// pdf.js, baixado só quando a pessoa abre um PDF (o iPhone mostra só a primeira página de um PDF
// dentro da página, e o WebView do Android não mostra nenhuma). A demonstração usa demo/pdfLib.ts.
import workerUrl from "pdfjs-dist/legacy/build/pdf.worker.min.mjs?url";

export async function openPdf(url: string) {
  const lib = await import("pdfjs-dist/legacy/build/pdf.mjs");
  lib.GlobalWorkerOptions.workerSrc = workerUrl;
  // isEvalSupported: a página não permite eval (CSP)
  return lib.getDocument({ url, isEvalSupported: false, withCredentials: true });
}
