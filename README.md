# Serveur Beasty

Relais WebSocket en Go. Seul dépôt public du projet.

Il crée les rooms, relaie les inputs vers l’owner, relaie les snapshots vers les joueurs, et peut écrire des stats sous une clé opaque. Il ne simule pas.

Build sans les clients :

```bash
CGO_ENABLED=0 go test -race ./...
```

Le contrat du protocole est dans ce dépôt. Les clients le parlent. Ils ne sont pas une dépendance.

## Licence

Copyright (C) 2026 Onivoid.

Ce programme est un logiciel libre, sous GNU Affero General Public License, version 3, telle que publiée par la Free Software Foundation. Le texte intégral est dans `LICENSE`. Il est distribué sans aucune garantie. Les autres dépôts de Beasty sont fermés et ne sont pas couverts par cette licence.
