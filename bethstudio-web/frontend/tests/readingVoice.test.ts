import assert from "node:assert/strict";
import test from "node:test";
import { DEVICE_VOICE, filterVoices, groupChunks, pickOf, parseReadingVoice, voiceLabel, type CloudVoice } from "../src/lib/readingVoice.ts";

test("escolha guardada: o padrão é a voz do aparelho; sem voz válida não usa serviço", () => {
  assert.deepEqual(parseReadingVoice(null), DEVICE_VOICE);
  assert.deepEqual(parseReadingVoice("{quebrado"), DEVICE_VOICE);
  assert.equal(parseReadingVoice('{"engine":"fishaudio","picks":{}}').engine, "device");
  assert.equal(parseReadingVoice('{"engine":"outro","picks":{"outro":{"voice":"abcdefgh"}}}').engine, "device");
  assert.equal(parseReadingVoice('{"engine":"mistral","picks":{"mistral":{"voice":"../../user"}}}').engine, "device");
  const v = parseReadingVoice('{"engine":"mistral","picks":{"mistral":{"voice":"voice_480","name":"Gabriela","model":"s3-pro"},"fishaudio":{"voice":"abcd1234","name":"Bia"}}}');
  assert.deepEqual([v.engine, pickOf(v, "mistral").model, voiceLabel(v)], ["mistral", "voxtral-mini-tts-3-1", "Gabriela (Mistral)"]);
  assert.equal(pickOf(v, "fishaudio").name, "Bia");
  assert.deepEqual(parseReadingVoice(JSON.stringify(v)), v);
});

test("escolha guardada quando só havia a ElevenLabs continua valendo", () => {
  const v = parseReadingVoice('{"engine":"eleven","voice":"abcdefgh12","name":"Ana","model":"eleven_v4"}');
  assert.deepEqual([v.engine, pickOf(v, "elevenlabs").model, voiceLabel(v)], ["elevenlabs", "eleven_v4", "Ana (ElevenLabs)"]);
  assert.equal(parseReadingVoice('{"engine":"device","voice":"abcdefgh12","name":"Ana"}').picks.elevenlabs?.name, "Ana");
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
