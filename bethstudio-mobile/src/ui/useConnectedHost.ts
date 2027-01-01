import { router } from "expo-router";
import { useEffect, useState, useSyncExternalStore } from "react";
import { connectAllowed } from "@/billing/access";
import { billing } from "@/billing/store";
import { prefs } from "@/phone/prefs";
import { loadHost } from "@/storage/secrets";

/** O servidor deste celular, com as preferências já lidas. Sem servidor ou sem assinatura, volta ao começo. */
export function useConnectedHost(): string | null {
  const [host, setHost] = useState<string | null>(null);
  const bill = useSyncExternalStore(billing.subscribe, billing.getSnapshot);
  const blocked = bill.checked && !connectAllowed(bill.required, bill.testBuild, bill.access);
  useEffect(() => {
    let alive = true;
    void Promise.all([loadHost(), prefs.load()]).then(([h]) => {
      if (!alive) return;
      if (h) setHost(h);
      else router.replace("/");
    });
    return () => {
      alive = false;
    };
  }, []);
  useEffect(() => {
    if (blocked) router.replace("/");
  }, [blocked]);
  return blocked ? null : host;
}
