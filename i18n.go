package main

import (
	"net/http"
	"strings"
)

const langCookie = "vigia-one-lang"

// translations holds every text the pages show, in pt and en. A key missing in one
// language fails TestTextsInBothLanguages.
var translations = map[string]map[string]string{
	"pt": {
		"title":           "vigia-one",
		"lede":            "A plataforma central do vigia: os apps que cada cliente roda na própria rede enviam para cá um resumo do que coletam, só de dentro para fora, e cada organização vê o seu num lugar só. Credenciais e acesso aos servidores ficam na rede do cliente.",
		"signin":          "Entrar",
		"account":         "Conta",
		"account_central": "Sua conta é cuidada no central.vigia.one",
		"logout":          "Sair",
		"org_lede":        "O que os apps desta organização enviaram.",
		"org_label":       "Organização",
		"org_switch":      "Trocar para esta organização",
		"role_":           "admin global",
		"role_owner":      "dono",
		"role_admin":      "admin",
		"role_editor":     "editor",
		"role_viewer":     "leitura",
		"installs":        "Instalações",
		"installs_none":   "Nenhuma instalação ainda. Crie uma com vigia-one install add.",
		"component":       "App",
		"inst_name":       "Nome",
		"last_seen":       "Último envio",
		"never":           "nunca",
		"revoked":         "revogada",
		"dropped":         "perdidos na fila",
		"version":         "Versão",
		"registra":        "Atualizações",
		"registra_lede":   "As rodadas publicadas no registra desta organização.",
		"rounds_none":     "Nenhuma rodada recebida ainda.",
		"security":        "segurança",
		"post":            "post",
		"upstream":        "notas",
		"notes":           "Novidades",
		"notes_lede":      "O que mudou em cada versão.",
		"home":            "Início",
		"source":          "código",
		"kicker":          "gcn · vigia-one",
		"hero_a":          "Um lugar só para",
		"hero_b":          "o que os apps veem",
		"part_of":         "parte da",
		"part_of_gcn":     "parte do",
		"error_title":     "Algo deu errado",
		"error_404":       "Página não encontrada.",
		"error_500":       "Erro interno. Tente de novo em instantes.",
		"error_other":     "Não foi possível atender o pedido.",
		"error_403":       "Sua conta não tem papel em nenhuma organização daqui. Peça um convite a quem cuida da sua organização.",
	},
	"en": {
		"title":           "vigia-one",
		"lede":            "The vigia central platform: the apps each client runs in its own network send here a summary of what they collect, only outbound, and each organization sees its own in one place. Credentials and access to the servers stay in the client's network.",
		"signin":          "Sign in",
		"account":         "Account",
		"account_central": "Your account is managed at central.vigia.one",
		"logout":          "Sign out",
		"org_lede":        "What this organization's apps have sent.",
		"org_label":       "Organization",
		"org_switch":      "Switch to this organization",
		"role_":           "global admin",
		"role_owner":      "owner",
		"role_admin":      "admin",
		"role_editor":     "editor",
		"role_viewer":     "viewer",
		"installs":        "Installations",
		"installs_none":   "No installation yet. Create one with vigia-one install add.",
		"component":       "App",
		"inst_name":       "Name",
		"last_seen":       "Last report",
		"never":           "never",
		"revoked":         "revoked",
		"dropped":         "lost in the queue",
		"version":         "Version",
		"registra":        "Updates",
		"registra_lede":   "The rounds published on this organization's registra.",
		"rounds_none":     "No round received yet.",
		"security":        "security",
		"post":            "post",
		"upstream":        "notes",
		"notes":           "Release notes",
		"notes_lede":      "What changed in each version.",
		"home":            "Home",
		"source":          "source code",
		"kicker":          "gcn · vigia-one",
		"hero_a":          "One place for",
		"hero_b":          "what the apps see",
		"part_of":         "part of",
		"part_of_gcn":     "part of",
		"error_title":     "Something went wrong",
		"error_404":       "Page not found.",
		"error_500":       "Internal error. Try again in a moment.",
		"error_other":     "The request could not be served.",
		"error_403":       "Your account has no role in any organization here. Ask whoever looks after your organization for an invitation.",
	},
}

// language picks pt or en: ?lang= (remembered in a cookie), then the cookie, then
// the browser's Accept-Language, then VIGIA_ONE_LANG.
func (s *server) language(w http.ResponseWriter, r *http.Request) string {
	if l := r.URL.Query().Get("lang"); translations[l] != nil {
		http.SetCookie(w, &http.Cookie{Name: langCookie, Value: l, Path: "/", MaxAge: 365 * 24 * 3600,
			HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}) // served over HTTPS behind the proxy
		return l
	}
	if c, err := r.Cookie(langCookie); err == nil && translations[c.Value] != nil {
		return c.Value
	}
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		if base := strings.SplitN(tag, "-", 2)[0]; translations[base] != nil {
			return base
		}
	}
	return s.cfg.lang
}
