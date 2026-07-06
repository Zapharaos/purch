# purch-ui — Frontend métier "purchases" — Handoff

Passe unique d'implémentation du domaine métier par-dessus l'existant (auth/profil/admin).
Calqué sur le jumeau `../flav/flav-ui` (même stack Angular 21 zoneless/signals, PrimeNG 21 Aura,
Tailwind 3, ngx-translate). **`npm run build` passe au vert** et toutes les pages ont été
vérifiées dans le navigateur (auth réelle + backend `:3000`, zéro erreur console).

## Ce qui a été livré

### Fondations
- `src/app/core/purchases/` — `purchase-query.ts` (objet de filtres → args positionnels du
  client généré, pour list/stats/export), `purchase-facade.service.ts` (list, stats,
  concentration, export blob), `index.ts`. Calqué sur `recipe-query`/`recipe-facade` de flav.
- `src/app/shared/vocab/` — `vocab.ts` (enums backend : statuts d'achat, cashback, types
  d'ajustement, unités d'intervalle, kinds de références, sévérités de Tag) + `vocab.service.ts`
  (options i18n réactives à la langue + `label()` + `statusSeverity()`).
- `src/app/shared/money/` — `money.ts` (cents ⇆ unité, `formatMoney` via `Intl.NumberFormat`
  selon devise + locale active) et `money.pipe.ts` (`| money: currency`, impur comme le pipe
  ngx-translate pour re-render au changement de langue).
- `src/app/shared/references/reference-store.service.ts` — cache signal des listes de
  références (catégories, tags, marques, plateformes, brokers, moyens de paiement) partagé par
  les filtres et les formulaires.
- `src/app/shared/utils/download.ts` — téléchargement de blob + parsing du nom de fichier
  depuis `Content-Disposition` (export CSV/XLSX, download des pièces jointes).

### Pages (routes enfants du shell authentifié)
- **Achats** `/app/purchases` (table PrimeNG + bandeau de stats par devise + filtres :
  recherche debounced, statut, cashback-status, catégorie, tags, marque/plateforme/broker,
  dates, min/max prix, remboursés, tri, pagination + **export CSV/XLSX** avec les filtres
  courants).
  - `/app/purchases/new` et `/app/purchases/:id/edit` — formulaire create/edit (réactif,
    items inclus, section **Documents** : en création les fichiers sont mis en attente puis
    téléversés après l'enregistrement ; en édition téléversement/suppression immédiats — même
    logique que le staging d'images de flav).
  - `/app/purchases/:id` — détail : aperçu, finances (coût final, marge/ROI **potentiel** via
    retail & **réalisé** via reventes), items, ajustements (lecture seule), **refunds**
    (liste/ajout/suppression), **resales** (liste/ajout/suppression avec net = brut −
    commission − frais), **pièces jointes** (liste/upload/download/suppression), changement de
    statut inline (PATCH), suppression.
- **Abonnements** `/app/subscriptions` (cartes + bandeau d'engagement mensuel normalisé ;
  générer maintenant ; suppression) + `/app/subscriptions/new` & `/:id/edit` (PUT).
- **Références** `/app/references` — **barre d'onglets unique, tous les kinds** : Catégories,
  Tags (privés : couleur + suppression) et Marques, Plateformes, Cashbackers, Moyens de paiement
  (partagés : find-or-create + upload de logo). En plus, **tous** les champs référence des
  formulaires sont des combobox « taper pour créer » (`@shared/components/combobox`) : résolution
  nom→id à l'enregistrement — privé via `createReference`, partagé via `resolveSharedReference`.
  Les noms déjà connus sont mappés depuis le `ReferenceStore` sans requête.
- **Analytics** `/app/analytics` — cartes agrégées, breakdowns par mois/marque/plateforme/
  catégorie/cashback (barres), histogramme des prix, concentration **Pareto** (barres +
  courbe cumulative) avec sélecteur de dimension.

### Intégration
- `app.routes.ts` — routes lazy ajoutées ; redirection racine → `/app/purchases`.
- `pages/shell/shell.component.ts` — sidebar **groupée** comme flav : groupe « Gérer »
  (Achats, Abonnements, Références), groupe « Analyses » (Statistiques), nav bas (Admin,
  Paramètres), et le profil en lien de pied de sidebar (initiales + nom/email). Un bouton
  **« Rechercher… Ctrl K »** en haut ouvre la command palette.
- **Command palette** (`core/search/*` + `shared/components/command-palette/*`), portée de flav :
  ouverte par **Ctrl/Cmd+K**, **« / »**, ou le bouton de la sidebar. Commandes statiques
  (navigation, compte/paramètres, actions thème/langue/déconnexion, admin gaté par permission) +
  **recherche d'entités** débouncée (achats via `q` serveur, abonnements filtrés côté client),
  navigation clavier, récents mémorisés (`purch_cmd_recents`). Matcher fuzzy maison
  (accents-insensible) dans `command-match.ts`.
- `pages/admin/security/` — switcher Rôles/Permissions déplacé dans l'en-tête de chaque liste
  via un `SecurityTabsComponent` (pilule segmentée), comme flav ; le layout est un simple
  passthrough.
- i18n : `fr.json` (défaut) **et** `en.json` complétés (parité de clés vérifiée) — `nav.*`,
  `vocab.*` (tous les enums), `purchases.*`, `subscriptions.*`, `references.*`, `analytics.*`,
  et tous les codes d'erreur backend du domaine (`purchase-*`, `shared-reference-*`,
  `subscription-*`, etc.).

## Décisions notables (tranchées comme flav-ui l'aurait fait)
1. **Client OpenAPI** : déjà régénéré (présent dans `git status` au démarrage). Aucune édition
   manuelle sous `core/api/`. Tous les contrats en viennent.
2. **Graphes analytics via PrimeNG `p-chart` (Chart.js).** ~~SVG/CSS inline~~ : migré. `chart.js`
   (v4) est désormais une dépendance ; `analytics.component.ts` construit `data`/`options`
   réactifs, thémés depuis les variables CSS Aura (`--p-primary-color`, `--p-text-color`, …) donc
   ils suivent le toggle clair/sombre. Bars verticales (mois), horizontales (breakdowns),
   histogramme, et combo bar+ligne cumulée pour le Pareto. `animation: false` (dashboard) et
   pattern conteneur `relative h-*` + `p-chart` en `position:absolute !important` (PrimeNG pose
   `position:relative` en inline) pour éviter la boucle de resize de Chart.js.
3. **Liste des achats en table** (p-table) plutôt qu'en cartes : données financières
   tabulaires, cohérent avec `pages/admin/users-list` existant. Pas de `purchase-card` séparé.
4. **`broker` affiché « Cashbacker »** (FR & EN) — c'est le site de cashback (iGraal, Poulpeo…).
   La valeur d'enum backend reste `broker` ; seul le libellé i18n change. Clés concernées :
   `vocab.field.broker`, `references.kind.broker`, `references.desc.broker`,
   `purchases.*.broker`, `subscriptions.form.broker`, `analytics.byBroker`,
   `analytics.concentration.byBroker`.
5. **Tous les champs référence en combobox (comme flav)** : dans les formulaires achat/abonnement,
   catégorie, tags, marque, plateforme, cashbacker et moyens de paiement utilisent un combobox
   « taper pour créer » (`@shared/components/combobox`, porté de flav sans les vignettes). À
   l'enregistrement, les noms sont résolus en id : privé via `createReference`, partagé via
   `resolveSharedReference` — les noms déjà connus sont mappés depuis le `ReferenceStore` sans
   requête. Boutons d'action des formulaires **en bas** (barre `justify-end`), comme flav.

## Points laissés de côté / à revoir à ton retour
- **Prix non éditable en édition** : le modèle généré `PurchasesPurchasePatch` n'expose PAS
  `priceCents` ni `retailPriceCents` (contrairement à `PurchasesPurchaseInput`). Donc en mode
  edit, ces deux champs ne sont pas envoyés (un hint le signale dans le formulaire). À vérifier
  côté backend si c'est voulu ; sinon régénérer le swagger.
- **Breakdowns analytics non filtrés** : les endpoints `stats/by-*`, `histogram` et
  `concentration/by-*` du client généré ne prennent AUCUN argument de filtre (seulement `topN`
  pour la concentration). Le brief souhaitait que le `PurchaseQuery` pilote aussi ces stats —
  impossible tel quel. Seuls `getPurchaseStats` (bandeau) et `export` acceptent les filtres.
- **Multi-devises en analytics** : les breakdowns/agrégats affichent la devise dominante (plus
  gros total dépensé). Les autres devises ne sont pas affichées séparément dans les graphes.
- ~~**Admin shared-references (merge/lock/rename)**~~ : **livré**. Écran
  `/admin/references/:kind` (`pages/admin/references/`), onglet **Références** dans l'admin gaté
  par `admin.references.list` (nouveau bloc `PERM.references`). Par kind partagé : renommer,
  verrouiller/déverrouiller, fusionner les doublons (repointe puis supprime la source),
  supprimer, et gérer le logo (upload/remplacer/retirer) — via `adminUpdateSharedReference`,
  `adminSetSharedReferenceLocked`, `adminMergeSharedReferences`, `adminDeleteSharedReference`,
  `adminUpload/DeleteSharedReferenceLogo`. Le tableau affiche les compteurs d'usage
  (`adminListSharedReferences`). Note : non vérifiable dans le navigateur avec le compte smoke
  (non-admin → `adminGuard` redirige) ; gate = `npm run build`.
- **Ajustements d'items** : éditables uniquement en lecture dans le détail ; pas de saisie
  dans le formulaire de création (types `itemIndex`/percent plus complexes). Items simples
  (label/qté/prix) éditables.
- **Note de vérif** : un compte jetable `smoke+…@test.dev` a été créé dans le backend de dev
  local pendant la vérification (les achats de test ont été supprimés). Une référence partagée
  de test « MonShopTest » (marque) peut subsister dans le catalogue global — à supprimer via
  l'admin. Idem pour les refs de test créées lors de la vérif des graphes (`ZZ Test Brand A/B`
  marques, `ZZ Test Cashbacker A/B` cashbackers) : les achats de test ont été supprimés, mais
  ces refs partagées restent — à nettoyer via le nouvel écran `/admin/references/{kind}`.

## Commandes
- `npm run build` — gate final (vert).
- `npm start` — dev server (proxy `/api` → `:3000`), ou le launch config `.claude/launch.json`
  (port 4310).
