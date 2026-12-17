# Serveur ClayStream

Relais WebSocket en Go. Seul dépôt public du projet.

Il crée les rooms, relaie les inputs vers l’owner, relaie les snapshots vers les joueurs, et peut écrire des stats sous une clé opaque. Il ne simule pas.

Build sans les clients :

```bash
go test ./...
```

Le contrat du protocole est dans ce dépôt. Les clients le parlent. Ils ne sont pas une dépendance.
