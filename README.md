# docx-agent

Un binaire unique, **sans dépendance** (ni Word, ni LibreOffice, ni Python), pour Windows et Linux (et macOS), qui permet à des **agents IA** de **lire et écrire des fichiers Word (.docx)** avec :

- **styles** : titres, styles du document ou d'un modèle, styles personnalisés (police, taille, couleur, gras, trame, espacements…), mise en forme caractère par caractère (gras, italique, souligné, couleur, surlignage, exposant, liens) ;
- **tableaux** : ligne d'en-tête, largeurs de colonnes, fusion de cellules (horizontale et verticale), trame de fond, contenu imbriqué (listes, images, tableaux dans les cellules) ;
- **images** : PNG, JPEG, GIF, BMP, depuis un fichier ou en base64, avec taille, alignement, texte alternatif et légende ; à la lecture, les images peuvent être extraites dans un dossier ;
- **listes** à puces et numérotées, multi-niveaux, sauts de page, propriétés du document, format de page ;
- **corrections ciblées** d'un document existant (paragraphe, cellule, ligne de tableau, style…) qui ne modifient que les mots changés, avec option **suivi des modifications Word** et **commentaires**.

Il fonctionne de deux façons :

1. **Ligne de commande** : entrées et sorties en JSON, faciles à appeler depuis n'importe quel agent ou script.
2. **Serveur MCP** (`docx-agent mcp`) : à brancher directement dans Claude Desktop, Claude Code, Cursor, etc.

## Installation

Récupérez le binaire de votre plateforme (dans `dist/` après compilation, ou dans les *Releases* GitHub) :

| Plateforme | Fichier |
|---|---|
| Windows x64 | `docx-agent-windows-amd64.exe` |
| Windows ARM | `docx-agent-windows-arm64.exe` |
| Linux x64 | `docx-agent-linux-amd64` |
| Linux ARM | `docx-agent-linux-arm64` |
| macOS | `docx-agent-darwin-arm64` / `-amd64` |

Pour compiler vous-même (Go ≥ 1.15) :

```bash
./build.sh
```

## Commandes

```text
docx-agent read <fichier.docx> [--format json|markdown|text] [--ids] [--images-dir DOSSIER] [--styles]
docx-agent styles <fichier.docx>
docx-agent create <sortie.docx> [--spec spec.json | --json '<json>' | stdin] [--template modele.docx]
docx-agent append <fichier.docx> [--spec ... | --json ...] [--after TEXTE | --before TEXTE] [-o sortie.docx]
docx-agent edit <fichier.docx> [--spec edits.json | --json ...] [-o sortie.docx]
docx-agent replace <fichier.docx> --find TEXTE --replace TEXTE [--find ... --replace ...] [-o sortie.docx]
docx-agent delete <fichier.docx> --text TEXTE [--all] [-o sortie.docx]
docx-agent comment <fichier.docx> (--block ID | --match TEXTE) --text COMMENTAIRE [--anchor TEXTE] [-o sortie.docx]
docx-agent schema      # documentation complète des formats JSON (à donner à l'agent)
docx-agent mcp         # serveur MCP sur stdio
```

Les commandes qui modifient un document (`append`, `edit`, `replace`, `delete`, `comment`) acceptent :
- `--track-changes` : les modifications sont enregistrées en **suivi des modifications** Word (acceptables/refusables une par une dans Word) ;
- `--author NOM` : auteur affiché sur les modifications et commentaires (par défaut `docx-agent`).

Les commandes d'écriture répondent `{"ok": true, "file": "...", "warnings": [...]}`. En cas d'erreur : `{"ok": false, "error": "..."}` et code de sortie 1.

### Lire

```bash
docx-agent read rapport.docx --format markdown           # vue compacte pour un LLM
docx-agent read rapport.docx --images-dir ./images > rapport.json   # structure complète + images extraites
```

Le JSON produit utilise **le même format** que la création : un agent peut lire, modifier le JSON et réécrire le document
(utilisez `--template rapport.docx` à la réécriture pour conserver les styles, en-têtes et pieds de page d'origine).

### Créer

```bash
docx-agent create rapport.docx --spec rapport.json
docx-agent create courrier.docx --template modele_entreprise.dotx --spec contenu.json
```

Exemple de `rapport.json` :

```json
{
  "properties": {"title": "Rapport trimestriel", "author": "Agent IA"},
  "page": {"size": "A4", "orientation": "portrait", "margin": 2.5},
  "styles": [
    {"name": "Important", "color": "C00000", "bold": true, "shading": "FFF2CC"}
  ],
  "blocks": [
    {"type": "title", "text": "Rapport trimestriel"},
    {"type": "heading", "level": 1, "text": "1. Synthèse"},
    {"type": "paragraph", "align": "justify", "runs": [
      {"text": "Le chiffre d'affaires est en "},
      {"text": "hausse de 12 %", "bold": true, "color": "00B050"},
      {"text": ". Détails sur "},
      {"text": "notre site", "link": "https://example.com"}
    ]},
    {"type": "paragraph", "style": "Important", "text": "Point d'attention : délais fournisseurs."},
    {"type": "list", "items": ["Objectif A", "Objectif B", {"text": "Sous-objectif", "level": 1}]},
    {"type": "list", "ordered": true, "items": ["Étape 1", "Étape 2"]},
    {"type": "table", "header": true, "headerShading": "D9E2F3", "widths": [5, 8, 3],
     "rows": [
       ["Produit", "Commentaire", "Qté"],
       ["Alpha", {"text": "En rupture", "bold": true, "shading": "FFF2CC"}, "12"],
       [{"text": "Total", "colspan": 2, "align": "right"}, "12"]
     ]},
    {"type": "image", "path": "graphique.png", "width": 14, "align": "center",
     "caption": "Figure 1 – Évolution des ventes", "alt": "Graphique des ventes"},
    {"type": "pagebreak"},
    {"type": "heading", "level": 1, "text": "2. Annexes"}
  ]
}
```

Les chemins d'images relatifs sont résolus par rapport au fichier spec. Les styles peuvent être désignés par leur identifiant ou leur nom, sans tenir compte de la casse (`"Heading 1"`, `"Titre 1"`, `"Quote"`, `"Table Grid"`…). Les styles du modèle sont utilisés en priorité ; les styles courants manquants sont ajoutés automatiquement.

### Modifier un document existant

```bash
# Remplir un modèle avec des champs {{...}} (fonctionne même si Word a découpé le texte en plusieurs morceaux)
docx-agent replace contrat.docx --find "{{CLIENT}}" --replace "ACME" --find "{{DATE}}" --replace "26/11/2026" -o contrat_acme.docx

# Insérer du contenu après un paragraphe donné (ou à la fin par défaut)
docx-agent append rapport.docx --after "2. Annexes" --json '[{"type":"paragraph","text":"Nouveau paragraphe"}]'

# Supprimer un paragraphe ou un tableau
docx-agent delete rapport.docx --text "Paragraphe obsolète"
```

Le reste du document (mise en page, en-têtes, pieds de page, styles, images existantes) est conservé tel quel.

## Faire relire et corriger un document par une IA

Exemple : un document de conception est relu par un agent qui corrige les erreurs ; vous validez ensuite chaque correction dans Word.

**1. L'agent lit le document avec les identifiants de blocs :**

```bash
docx-agent read conception.docx --format markdown --ids
```
```text
# [#1] 1. Architecture
[#2] Le systeme est compose de trois modules : **API, moteur et interface**. Les données sont dans une base MySQL.
[#3 list]
- [item 0] Le module API expose des services REST.
[#5 table]
| Composant | Technologie | Responsable |
| API | Python 3.8 | Equipe A |
[#9] L'authentification utilise des mots de passe stockés en MD5.
```

**2. L'agent produit ses corrections (`corrections.json`) :**

```json
{"author": "Relecteur IA", "edits": [
  {"op": "set_text", "block": 2, "text": "Le système est composé de trois modules : API, moteur et interface. Les données sont dans une base PostgreSQL."},
  {"op": "set_cell", "block": 5, "row": 1, "col": 1, "text": "Python 3.12"},
  {"op": "insert_row", "block": 5, "cells": ["Interface", "React", "Equipe C"]},
  {"op": "comment", "block": 9, "anchor": "MD5", "text": "MD5 n'est pas sûr : utiliser Argon2id."},
  {"op": "insert", "block": 9, "blocks": [{"type": "heading", "level": 2, "text": "3.1 Chiffrement"}]},
  {"op": "replace", "find": "v1.0", "replace": "v1.1"}
]}
```

**3. Application en suivi des modifications, dans une copie :**

```bash
docx-agent edit conception.docx --spec corrections.json --track-changes -o conception_revue.docx
```

Dans Word, chaque correction apparaît barrée/soulignée et peut être acceptée ou refusée ; les commentaires apparaissent dans la marge.
Seuls les mots modifiés sont touchés : la mise en forme du reste du paragraphe (gras, liens, champs, images), les styles, tableaux, images, en-têtes et pieds de page sont conservés.

Opérations disponibles dans `edits` (identifiants = `[#n]` de `read --ids` ou champ `id` du JSON ; tous les numéros commencent à 0) :

| Opération | Effet |
|---|---|
| `set_text` | réécrit un paragraphe ou titre (`item` pour un élément de liste ; `runs` pour imposer une mise en forme) |
| `set_cell` | modifie une cellule (`row`, `col`) |
| `insert_row` / `delete_row` | ajoute une ligne (copie la mise en forme de la ligne `row`, par défaut la dernière) / supprime une ligne |
| `insert` | insère des blocs (même format que `create`) avant/après un bloc (`position`) |
| `delete` | supprime un paragraphe, tableau, image, liste ou élément de liste |
| `set_style` | change le style d'un paragraphe |
| `comment` | ajoute un commentaire sur un bloc, ou sur un passage précis (`anchor`) |
| `replace` | rechercher/remplacer dans tout le document, en-têtes et pieds de page compris |

`"match": "texte"` peut remplacer `"block"` pour viser le premier bloc qui contient ce texte. Les identifiants font toujours référence au document tel qu'il a été lu, même si plusieurs corrections sont envoyées d'un coup.
La lecture d'un document contenant des modifications suivies montre le texte comme si elles étaient acceptées, et indique le nombre de modifications en attente (`trackedChanges`) ainsi que les commentaires.

## Utilisation avec des agents IA

### Via MCP (recommandé)

Outils exposés : `docx_read`, `docx_list_styles`, `docx_create`, `docx_append`, `docx_edit`, `docx_replace`, `docx_delete`, `docx_schema`.

Claude Desktop (`claude_desktop_config.json`) ou tout client MCP :

```json
{
  "mcpServers": {
    "docx": {
      "command": "C:\\outils\\docx-agent-windows-amd64.exe",
      "args": ["mcp"]
    }
  }
}
```

Claude Code :

```bash
claude mcp add docx -- /usr/local/bin/docx-agent mcp
```

### Via la ligne de commande

Donnez à l'agent un outil « shell » et la sortie de `docx-agent schema` dans ses instructions. Exemple d'instruction système :

> Pour lire un fichier Word, exécute `docx-agent read FICHIER --format markdown`. Pour créer un document, écris une spec JSON (format : `docx-agent schema`) puis exécute `docx-agent create SORTIE.docx --spec SPEC.json`. Vérifie le champ `warnings` de la réponse.

## Limites

- Formats `.docx` / `.dotx` uniquement (pas l'ancien `.doc` binaire).
- Images : PNG, JPEG, GIF, BMP (pas SVG/WebP).
- Non pris en charge en écriture : zones de texte, formes, graphiques Word natifs, table des matières, notes de bas de page. Ces éléments sont **préservés** lors des modifications (`append`, `edit`, `replace`, `delete`) mais ignorés à la lecture (hormis le texte des en-têtes et pieds de page).
- Les corrections ciblées (`edit`) portent sur le corps du document ; dans les en-têtes et pieds de page, seul `replace` est disponible.
- `create --template` à partir d'un JSON relu entièrement perd les éléments ci-dessus : pour corriger un document, préférez `edit`.

## Développement

```bash
go test ./...
go vet ./...
./build.sh
```

La CI GitHub (`.github/workflows/ci.yml`) teste et compile à chaque push (binaires disponibles dans les *artifacts* de l'exécution).

Pour publier une version avec les binaires dans **Releases** :
- dans GitHub : onglet **Actions** → workflow **ci** → **Run workflow**, saisir la version (ex. `v1.0.0`) ;
- ou en ligne de commande : `git tag v1.0.0 && git push origin v1.0.0`.

Licence : MIT.
