import { insertAt, parseDataImage, readClipboard, type ClipPort } from "../paste";

const clip = (o: { text?: string; image?: string; deny?: boolean } = {}): ClipPort & { reads: string[] } => {
  const reads: string[] = [];
  return {
    reads,
    hasText: async () => o.text !== undefined,
    hasImage: async () => o.image !== undefined,
    getText: async () => {
      reads.push("text");
      return o.deny ? "" : o.text!;
    },
    getImage: async () => {
      reads.push("image");
      return o.deny ? null : { data: o.image! };
    },
  };
};

it("texto ganha da imagem; quebra de linha do Windows vira \\n", async () => {
  const c = clip({ text: "a\r\nb", image: "x" });
  expect(await readClipboard(c)).toEqual({ kind: "text", text: "a\nb" });
  expect(c.reads).toEqual(["text"]);
});

it("imagem, nada copiado e leitura negada", async () => {
  expect(await readClipboard(clip({ image: "data:image/jpeg;base64,AAAA" }))).toEqual({ kind: "image", data: "data:image/jpeg;base64,AAAA" });
  const empty = clip();
  expect(await readClipboard(empty)).toEqual({ kind: "empty" });
  expect(empty.reads).toEqual([]);
  expect(await readClipboard(clip({ text: "x", deny: true }))).toEqual({ kind: "denied" });
  expect(await readClipboard(clip({ image: "x", deny: true }))).toEqual({ kind: "denied" });
  expect(await readClipboard({ ...clip(), hasText: async () => Promise.reject(new Error("x")) })).toEqual({ kind: "denied" });
});

it("entra no cursor, troca a seleção e, sem cursor, vai ao fim", () => {
  expect(insertAt("abcd", { start: 2, end: 2 }, "-")).toEqual({ text: "ab-cd", cursor: 3 });
  expect(insertAt("abcd", { start: 1, end: 3 }, "-")).toEqual({ text: "a-d", cursor: 2 });
  expect(insertAt("abcd", null, "!")).toEqual({ text: "abcd!", cursor: 5 });
  // o cursor ficou de um texto maior, já apagado
  expect(insertAt("ab", { start: 9, end: 9 }, "!")).toEqual({ text: "ab!", cursor: 3 });
});

it("só aceita a imagem em data URI de png ou jpeg", () => {
  expect(parseDataImage("data:image/png;base64,QUJD\n")).toEqual({ mime: "image/png", base64: "QUJD" });
  expect(parseDataImage("data:image/heic;base64,QUJD")).toBeNull();
  expect(parseDataImage("QUJD")).toBeNull();
});
