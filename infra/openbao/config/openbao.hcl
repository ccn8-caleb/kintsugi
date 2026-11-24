# OpenBao server for Kintsugi development (infra/openbao/README.md).
# Single node, Raft storage on the openbao-data volume, auto-unsealed with a
# static key (secrets/unseal.key, created by cmd/baosetup): restarts come back
# unsealed. Fine for a dev box; production should use a KMS/HSM seal and TLS.

storage "raft" {
  # /openbao/file is the directory the image hands to the openbao user.
  path    = "/openbao/file"
  node_id = "kintsugi-1"
}

listener "tcp" {
  address     = "0.0.0.0:8200"
  # Plain HTTP: published on 127.0.0.1 only, and reached by the portal over a
  # private Compose network.
  tls_disable = true
}

seal "static" {
  current_key_id = "kintsugi-dev-1"
  current_key    = "file:///openbao/unseal.key"
}

# No swap-locking inside a container without IPC_LOCK; acceptable for development.
disable_mlock = true
api_addr      = "http://openbao:8200"
cluster_addr  = "http://openbao:8201"
ui            = true
