# App do Beth Studio (iOS e Android)

- Código aberto, licença MIT, como o resto do repositório. Pago é só o app
  pronto nas lojas (assinatura). Quem quiser compila o seu (`README.md`):
  nada pode prender quem compila na tela de assinatura, e a versão da loja não
  muda por causa disso (`src/billing/access.ts`, `SELF_BUILD`).
- A página web do celular é gratuita e continua completa. Não tire nada dela
  porque o app tem.
- Este repositório é público. Não entram aqui: endereços e nomes de máquinas,
  ids de contas e de projetos, preços em estudo, planos de negócio, chaves.
- `src/shared/` é cópia de `../bethstudio-web/frontend/src/shared`: mude lá e
  rode `npm run sync:shared`. `corepack pnpm build:phone-demo` (lá) grava
  `src/demo/demoPage.generated.ts` aqui.
- O que o app precisa do PC chega ao Studio antes do app que depende dele.
- Antes de commitar: `npm run verify` (o CI roda o mesmo).
- Dependência nova: confira a licença. Nada de GPL, LGPL ou AGPL.
- Valem também as regras do `AGENTS.md` da raiz.
