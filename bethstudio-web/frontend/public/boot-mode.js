// Antes da primeira pintura: a janela de Configurações tem a sua tela de abertura (index.html).
if (new URLSearchParams(location.search).get("mode") === "settings") document.documentElement.classList.add("boot-settings");
if (new URLSearchParams(location.search).get("mode") === "routerstats") document.documentElement.classList.add("boot-settings", "boot-stats");
