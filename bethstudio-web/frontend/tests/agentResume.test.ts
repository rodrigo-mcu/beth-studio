import { test } from "node:test";
import assert from "node:assert/strict";
import { offerLeftOut, offerReasonText, resumeBannerText, resumeCommandPreview, type ResumeOffer } from "../src/lib/agentResume.ts";

const o = (pane: number, ended = false): ResumeOffer => ({ pane_id: pane, old_pane: pane + 10, agent: "claude", session_id: "s" + pane, ended });

test("texto da faixa de retomar", () => {
  assert.equal(resumeBannerText([]), null);
  assert.equal(resumeBannerText([o(1)]), "1 terminal tinha uma sessão do Claude antes do reinício. Retomar?");
  assert.equal(resumeBannerText([o(1), o(2)]), "2 terminais tinham uma sessão do Claude antes do reinício. Retomar?");
  assert.equal(resumeBannerText([o(1, true)]), "1 terminal tinha uma sessão do Claude antes do reinício (já encerrada). Retomar?");
  assert.equal(resumeBannerText([o(1), o(2, true), o(3)]), "3 terminais tinham uma sessão do Claude antes do reinício (2 abertas). Retomar?");
});

test("comando de retomar mostrado", () => {
  assert.equal(resumeCommandPreview("", "abc"), "claude --resume abc");
  assert.equal(resumeCommandPreview("claude -r {id} --x", "abc"), "claude -r abc --x");
});

test("faixa mostra quem ficou de fora e o motivo", () => {
  const big: ResumeOffer = { ...o(4), history_mb: 1339, reason: "grande" };
  const empty: ResumeOffer = { ...o(5), no_history: true, reason: "sem_conversa" };
  assert.equal(offerLeftOut(big), true);
  assert.equal(offerLeftOut(empty), true);
  assert.equal(offerLeftOut(o(1, true)), false);
  assert.equal(offerLeftOut({ ...o(6), reason: "incerta" }), true);
  assert.match(offerReasonText(big) ?? "", /1339 MB/);
  assert.match(offerReasonText(empty) ?? "", /sem conversa gravada/);
  assert.equal(offerReasonText(o(1)), null);
  assert.match(offerReasonText({ ...o(1), reason: "grupo" }) ?? "", /Abrir grupo/);
  assert.equal(
    resumeBannerText([o(1), big, empty]),
    '3 terminais tinham uma sessão do Claude antes do reinício. Retomar? 2 ficam de fora de "Retomar todas" (o motivo está em Escolher).',
  );
  assert.equal(resumeBannerText([big]), "1 terminal tinha uma sessão do Claude antes do reinício; ficou de fora da retomada (o motivo está em Escolher).");
});
