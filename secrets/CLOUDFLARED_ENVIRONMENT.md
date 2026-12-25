# Cloudflared token format

Put this in `secrets/cloudflared-environment.age`:
https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/configure-tunnels/tunnel-run-parameters/#token

```sh
TUNNEL_TOKEN="ey..."
```

Test manually:

```sh
TUNNEL_TOKEN="ey..." cloudflared tunnel --no-autoupdate --post-quantum run
```

Edit with your PQ age key:

```sh
cd secrets
agenix -e cloudflared-environment.age -i ~/.config/age/pq-key.txt
```
