# OpenBao for Kintsugi (examples/platform-services). One node, Raft storage on the
# openbao-data volume, unsealed at start with a static key the container created on
# that volume. Good for one host; for production use a KMS or HSM seal, TLS and a
# key kept apart from the data.

storage "raft" {
  path    = "/openbao/file"
  node_id = "kintsugi-1"
}

listener "tcp" {
  address = "0.0.0.0:8200"
  # Plain HTTP: published on 127.0.0.1 only.
  tls_disable = true
}

seal "static" {
  current_key_id = "kintsugi-1"
  current_key    = "file:///openbao/file/unseal.key"
}

# No swap-locking inside a container without IPC_LOCK.
disable_mlock = true
api_addr      = "http://openbao:8200"
cluster_addr  = "http://openbao:8201"
ui            = true
