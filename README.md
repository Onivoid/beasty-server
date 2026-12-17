# Serveur Beasty

Relais WebSocket en Go. Seul dépôt public du projet.

Il crée les rooms, relaie les inputs vers l’owner, relaie les snapshots vers les joueurs, et peut écrire des stats sous une clé opaque. Il ne simule pas.

Build sans les clients :

```bash
go test -race ./...
CGO_ENABLED=0 go build -o beasty ./cmd/beasty
```

## Protocole

Version 1, en JSON, sur WebSocket.

`POST /rooms` ouvre une room. Il rend un jeton de 128 bits et une clef d'hôte. Le premier message d'une connexion est `join`, avec le jeton. La clef d'hôte désigne l'owner.

Les messages suivants sont `input`, `snapshot`, `object_cmd`, `kick`, `lock` et `error`. Un snapshot qui n'arrive pas du socket owner est refusé. Un input au-delà de 40 par seconde est jeté. L'owner parti, la room passe en pause.

Le serveur recopie le snapshot tel qu'il arrive. Le poids d'un corps, en kilos, peut y être. Le serveur ne s'en sert pas : il ne simule pas.

La présence `join` et `resume` porte le nom affiché. Ce nom ne va pas dans les logs. L'input reçu par l'hôte indique qui l'a envoyé. Une page locale sur un autre port peut ouvrir le socket. Une origine quelconque, non.

Le contrat du protocole est dans ce dépôt. Les clients le parlent. Ils ne sont pas une dépendance.

Une visite compte sous `HMAC-SHA256(pepper, provider + id)`, ou sous le pseudo normalisé s'il n'y a pas d'id. Le pepper reste dans la config. Le fichier ne reçoit que la clé et des compteurs. S'il ne s'ouvre pas, la room continue.

## Licence

Copyright (C) 2026 Onivoid.

Ce programme est un logiciel libre, sous GNU Affero General Public License, version 3, telle que publiée par la Free Software Foundation. Le texte intégral est dans `LICENSE`. Il est distribué sans aucune garantie. Les autres dépôts de Beasty sont fermés et ne sont pas couverts par cette licence.
