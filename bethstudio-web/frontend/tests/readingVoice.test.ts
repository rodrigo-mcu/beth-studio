import assert from "node:assert/strict";
import test from "node:test";
import { DEVICE_VOICE, filterVoices, groupChunks, parseReadingVoice, voiceLabel, type CloudVoice } from "../src/lib/readingVoice.ts";

test("escolha guardada: o padrão é a voz do aparelho; sem voz válida não usa a ElevenLabs", () => {
  assert.deepEqual(parseReadingVoice(null), DEVICE_VOICE);
  assert.deepEqual(parseReadingVoice("{quebrado"), DEVICE_VOICE);
  assert.equal(parseReadingVoice('{"engine":"eleven"}').engine, "device");
  assert.equal(parseReadingVoice('{"engine":"eleven","voice":"../../user"}').engine, "device");
  const v = parseReadingVoice('{"engine":"eleven","voice":"abcdefgh12","name":"Ana","model":"inventado"}');
  assert.deepEqual([v.engine, v.model, voiceLabel(v)], ["eleven", "eleven_flash_v2_5", "Ana (ElevenLabs)"]);
});

test("blocos: o primeiro é curto, nenhum passa do limite e nada se perde", () => {
  const s = Array.from({ length: 20 }, (_, i) => `Frase número ${i} com algum texto dentro dela.`);
  const g = groupChunks(["Pronto", ...s]);
  assert.ok(g[0].startsWith("Pronto. Frase") && g[0].length <= 120);
  assert.ok(g.length < 5 && g.every((b) => b.length <= 400));
  assert.equal(g.join(" "), ["Pronto.", ...s].join(" "));
  assert.deepEqual(groupChunks([]), []);
});

test("lista: português e as suas; a busca vale para todas, sem acento", () => {
  const list: CloudVoice[] = [{ id: "1", name: "Minha", own: true }, { id: "2", name: "Ana", portuguese: true, gender: "female" }, { id: "3", name: "José", gender: "male" }];
  assert.deepEqual(filterVoices(list, "", true).map((v) => v.id), ["1", "2"]);
  assert.deepEqual(filterVoices(list, "jose", true).map((v) => v.id), ["3"]);
  assert.deepEqual(filterVoices(list, "feminina", false).map((v) => v.id), ["2"]);
});
