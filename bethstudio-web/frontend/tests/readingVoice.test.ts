import assert from "node:assert/strict";
import test from "node:test";
import { chooseVoice, chunksFor, costHint, DEVICE_VOICE, filterVoices, groupChunks, pickOf, parseReadingVoice, serviceOf, servicesFor, voiceLabel, withModel, type CloudVoice } from "../src/lib/readingVoice.ts";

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

test("Kokoro: só aparece quando o PC diz que tem; a voz escolhida volta do disco", () => {
  const st = { state: "absent", done: 0, total: 1 } as const;
  const has = (s: Parameters<typeof servicesFor>[0]) => servicesFor(s).some((x) => x.id === "kokoro");
  assert.deepEqual([has(undefined), has(null), has({ ...st, supported: false }), has({ ...st, supported: true })], [false, false, false, true]);
  assert.equal(servicesFor(null).length, 3);
  const v = parseReadingVoice('{"engine":"kokoro","picks":{"kokoro":{"voice":"pf_dora","name":"Dora","model":"v1.0"}}}');
  assert.deepEqual([v.engine, voiceLabel(v)], ["kokoro", "Dora (Kokoro)"]);
  assert.doesNotMatch(costHint(serviceOf("kokoro")), /saldo|vai para/);
  assert.match(costHint(serviceOf("mistral")), /vai para a Mistral e gasta o saldo/);
});

test("Kokoro: blocos pequenos, para começar logo e não parar entre eles", () => {
  const s = Array.from({ length: 12 }, (_, i) => `Frase número ${i} com algum texto dentro.`);
  const g = chunksFor("kokoro", s);
  assert.ok(g[0].length <= 60 && g.every((b) => b.length <= 130));
  assert.equal(g.join(" "), s.join(" "));
  assert.deepEqual(chunksFor("mistral", s), groupChunks(s));
});

test("escolher na tela: a voz em uso só muda quando a nova está pronta", () => {
  const bia = parseReadingVoice('{"engine":"fishaudio","picks":{"fishaudio":{"voice":"abcd1234","name":"Bia"}}}');
  assert.equal(chooseVoice(DEVICE_VOICE, "kokoro", false), null); // ainda não baixou
  assert.equal(chooseVoice(bia, "kokoro", false), null);
  assert.equal(chooseVoice(bia, "mistral", true), null); // tem chave, falta a voz
  assert.equal(chooseVoice(bia, "elevenlabs", false), null); // sem chave
  const k = chooseVoice(bia, "kokoro", true);
  assert.deepEqual([k?.engine, k && voiceLabel(k), k?.picks.fishaudio?.name], ["kokoro", "Dora (Kokoro)", "Bia"]);
  assert.equal(k && chooseVoice(k, "fishaudio", true)?.engine, "fishaudio");
  assert.equal(chooseVoice(bia, "device", true)?.engine, "device");
  assert.equal(chooseVoice(DEVICE_VOICE, "device", true), null); // já é ela
  const alex = parseReadingVoice('{"engine":"device","picks":{"kokoro":{"voice":"pm_alex","name":"Alex"}}}');
  assert.equal(chooseVoice(alex, "kokoro", true)?.picks.kokoro?.name, "Alex");
});

test("trocar a qualidade de um serviço sem voz escolhida não tira a voz em uso", () => {
  const k = parseReadingVoice('{"engine":"kokoro","picks":{"kokoro":{"voice":"pf_dora","name":"Dora"}}}');
  const v = withModel(k, "elevenlabs", "eleven_v4");
  assert.deepEqual([v.engine, pickOf(v, "elevenlabs").model], ["kokoro", "eleven_v4"]);
});
