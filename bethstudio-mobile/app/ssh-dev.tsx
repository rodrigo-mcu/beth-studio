import { Redirect } from "expo-router";
import { bethSsh } from "../modules/beth-ssh/src";
import { SshDev } from "@/ui/SshDev";

// Prova técnica do SSH (docs/SSH.md). Só abre no build de prova; no app
// normal o módulo nativo não existe e bethstudio://ssh-dev volta à tela inicial.
export default function SshDevRoute() {
  return bethSsh?.devScreen ? <SshDev ssh={bethSsh} /> : <Redirect href="/" />;
}
