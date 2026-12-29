# purch-ui — conventions

Angular 21 standalone / **zoneless** / signals SPA. PrimeNG 21 (preset `AppPreset` = Aura + palette émeraude, `@core/theme/app-preset`) + TailwindCSS 3 +
`@ngx-translate`. Twin project: `../flav/flav-ui` — imite ses conventions. Le domaine métier
"purchases" est décrit dans [`FRONTEND-HANDOFF.md`](FRONTEND-HANDOFF.md).

## UI / PrimeNG — taille des champs de formulaire (IMPORTANT)

**Tous les contrôles de formulaire, filtre et barre d'action sont en taille `small`.** Sois
cohérent : un champ non-small à côté de champs small casse l'alignement. La taille `small`
s'applique aussi au **contenu des panneaux ouverts** (options des `p-select` / `p-multiselect`).

Comment appliquer selon le composant :
- `input` → `<input pInputText pSize="small" …>`
- `textarea` → `<textarea pTextarea pSize="small" …>`
- `p-select` → `size="small"`
- `p-multiselect` → `size="small"`
- `p-button` → `size="small"`
- `p-inputnumber` → **pas de prop `size`** : passer `[inputStyleClass]="'w-full !py-1.5 !text-sm'"`
- `p-datepicker` → `[inputStyleClass]="'!py-1.5 !text-sm'"` (+ `styleClass="w-full"`)
- `app-combobox` (custom, `@shared/components/combobox`) → déjà en `text-sm` / `min-h-[2.1rem]`,
  aligné sur small, rien à ajouter.

Largeur : `styleClass="w-full"` (ou `class="w-full"` pour input/textarea) dans les grilles de
formulaire. Labels de champ : `class="text-xs font-medium uppercase tracking-wide text-surface-500"`.

## Formulaires — disposition (comme flav)
- En haut : lien retour + titre uniquement. **Pas de boutons dans l'en-tête.**
- En bas : barre d'action `<div class="flex justify-end gap-2">` avec Annuler (secondary/text)
  puis Enregistrer (submit).
- Tout champ "référence" (catégorie, tags, marque, plateforme, cashbacker, moyens de paiement)
  est un `app-combobox` (taper-pour-créer), **pas** un `p-select`/`p-multiselect`. Résolution
  nom→id à la sauvegarde : privé via `createReference`, partagé via `resolveSharedReference`
  (les noms déjà connus sont mappés depuis le `ReferenceStore` sans requête).

## Autres conventions
- Composants **standalone**, `ChangeDetectionStrategy.OnPush`, état en **signals**.
- Un composant = un `.ts` + un `.html` séparé (`templateUrl`), **pas de template inline**
  (comme flav). Les `styles` PrimeNG spécifiques restent inline (`styles: [...]`).
- i18n **runtime** via ngx-translate : aucun texte en dur ; toute clé ajoutée va dans
  `fr.json` (défaut) **et** `en.json` (parité stricte des clés).
- Ne jamais éditer `src/app/core/api/` à la main (client OpenAPI généré).
- Erreurs : `apiErrorMessage(translate, err)` (`@core/i18n/error-message`) + toasts PrimeNG ;
  suppressions via `ConfirmationService`.
- Page `/app/references` : gère **tous** les kinds (barre d'onglets unique) — privés
  (catégories, tags : couleur + suppression) et partagés (marques, plateformes, cashbackers,
  moyens de paiement : find-or-create + logo). Les partagés peuvent aussi être créés en ligne
  depuis les formulaires (combobox).
