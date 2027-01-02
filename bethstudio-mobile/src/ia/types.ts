// Contrato da conversa com IA com o PC: bethstudio-web/docs/phone-ia-api.md (v1).

export const API_VERSION = 1;

export type ReplyState = "aceita" | "chamando" | "recebendo" | "pronta" | "parada" | "falhou" | "interrompida";

export interface Message {
  id: string;
  papel: "pessoa" | "modelo";
  texto: string;
  em: number;
  responde?: string;
  provedor?: string;
  modelo?: string;
  estado?: ReplyState;
  nota?: "tamanho" | "recusa" | "contexto";
  codigo?: string;
  erro?: string;
  pode_ter_cobrado?: boolean;
  custo_usd?: number;
  custo_estimado?: boolean;
  /** gastou a cota ou o saldo da pessoa no programa do PC, e não o limite em dólares */
  cota?: boolean;
  /** trocada por "Gerar de novo" */
  substituida?: boolean;
  /** id do envio que pediu esta resposta */
  envio?: string;
}

export interface Conversation {
  id: string;
  titulo: string;
  criada: number;
  atualizada: number;
  revisao: number;
  provedor: string;
  modelo: string;
  mensagens: Message[];
  marca?: string;
}

export interface Summary {
  id: string;
  titulo: string;
  trecho: string;
  atualizada: number;
  revisao: number;
  provedor: string;
  modelo: string;
  respondendo: boolean;
}

export interface Model {
  id: string;
  nome: string;
  /** US$ por 1 milhão de tokens */
  entrada?: number;
  saida?: number;
  longo_acima?: number;
  longo_entrada?: number;
  longo_saida?: number;
}

export interface Provider {
  id: string;
  nome: string;
  empresa: string;
  politica: string;
  gasto_em: string;
  consentimento: boolean;
  /** versão do aviso deste provedor; sem ela (PC anterior), a 1 */
  consentimento_versao?: number;
  /** o que o aviso precisa dizer deste provedor: país, uso do texto em treino, idade */
  avisos?: string[];
  modelos: Model[];
  /** "conta": a assinatura já logada no PC; "provedor": um provedor do Claude Studio; ausente: chave de API */
  tipo?: "conta" | "provedor";
  /** o que a conversa gasta, em palavras */
  uso?: string;
  /** quantos modelos só vêm na lista completa (catalogo?todos=1) */
  mais_modelos?: number;
  /** `politica` é só o site da empresa */
  so_site?: boolean;
}

export interface Spend {
  mes: string;
  limite_usd: number;
  gasto_usd: number;
  reservado_usd: number;
}

export interface Catalog {
  versao: number;
  ligado: boolean;
  consentimento_versao: number;
  precos_em: string;
  provedores: Provider[];
  indisponiveis: { id: string; nome: string; motivo: string }[];
  /** nomes de quem serve com chave de API; um PC anterior não manda */
  aceitos?: string[];
  gasto: Spend;
}

export interface SendRequest {
  id: string;
  revisao: number;
  texto: string;
  provedor: string;
  modelo: string;
  refazer?: string;
  /** este app mostra Permitir/Negar; sem isto o PC nega sozinho */
  permissoes?: boolean;
}

/** O programa do PC pede para usar uma ferramenta. */
export interface Ask {
  id: string;
  servidor?: string;
  ferramenta: string;
  detalhe?: string;
  /** dá para permitir até a conversa fechar no PC; um PC anterior não manda */
  sessao?: boolean;
}

export interface SendReply {
  resposta_id: string;
  revisao: number;
  titulo: string;
  quase_cheia?: boolean;
}

export interface Events {
  /** `uso`: o que está sendo usado agora (vazio = nada); `pedido`: falta a permissão; `respondido`: ele saiu da tela */
  eventos: { n: number; tipo: "texto" | "fim" | "uso" | "pedido" | "respondido"; texto?: string; resposta?: Message; uso?: string; pedido?: Ask }[];
  ultimo: number;
  fim: boolean;
  estado: ReplyState;
  reinicio?: boolean;
  resposta?: Message;
}

export const running = (s: ReplyState | undefined) => s === "aceita" || s === "chamando" || s === "recebendo";

/**
 * Até que versão do aviso este app sabe mostrar (src/ui/ia/ConsentSheet.tsx). 1 = texto comum; 2 = mais os
 * `avisos` do provedor. Provedor com versão maior: o app pede para ser atualizado.
 */
export const CONSENT_VERSION = 2;

export const consentVersion = (p: Pick<Provider, "consentimento_versao">) => p.consentimento_versao ?? 1;
