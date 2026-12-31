# cypher_speech

The service that says Cypher's lines in a voice of her own, in a container that
can reach nothing. Cypher's page asks it for a sentence at a time and gets a
sound back. The `cypher` role installs the rest of Cypher.

## Requirements

- Debian 13 on x86-64, with systemd and 2 GiB of memory. It uses about 1.3.
- Ansible has to reach the host some other way than the network, such as
  through Incus. The firewall allows no SSH unless you list it.
- Git, tar and [uv](https://docs.astral.sh/uv/) on the control node, which can
  be another kind of machine. uv fetches Python 3.13 there if it's missing.
- Her voice: a folder with a file for each mood.
- The user `cypher-speech`, and a certificate and key that it can read, already
  on the host. The certificate names the address that Cypher calls.
- Another way out for the host's own updates. The role installs Python before
  it sets the firewall. After that apt gets out only if
  `cypher_speech_host_outbound` lists its user, `_apt`, and a proxy.

## Role variables

| Variable | Default | Description |
|----------|---------|-------------|
| `cypher_speech_source_repo` | `""` | The Git repository to install from. An address with a user name or token in it is refused, unless it's SSH and only names the user. |
| `cypher_speech_source_version` | `""` | The full commit. Branches and tags are refused. |
| `cypher_speech_platform` | `x86_64-manylinux_2_28` | The kind of machine to gather packages for, as uv names it. |
| `cypher_speech_python` | `"3.13"` | Debian's own Python version. |
| `cypher_speech_voice` | `""` | A folder on the control node with her eight files. If it's empty, those on the host stay. |
| `cypher_speech_token` | `""` | What Cypher signs in with, of at least 32 characters. |
| `cypher_speech_clients` | `[]` | Each IPv4 address that may ask. Nobody else reaches the port. |
| `cypher_speech_port` | `8444` | The port. |
| `cypher_speech_tls_cert` | `""` | The path of the certificate on the host. |
| `cypher_speech_tls_key` | `""` | The path of its key on the host. |
| `cypher_speech_model` | Pocket TTS, Whisper and WeSpeaker | The files of the models: a `name`, a `url` and a `sha256` for each. A name can have a folder in it. |
| `cypher_speech_learns` | `false` | Whether it may learn the owner's voice, to leave out everybody else's. The commit has to be one that knows `--owner`. |
| `cypher_speech_starts_within` | `180` | Seconds to wait for it to listen. |
| `cypher_speech_host_inbound` | `[]` | Who else may connect to the host, as in `strict_firewall`. |
| `cypher_speech_host_outbound` | `[]` | What the host's own users may connect to, as in `strict_firewall`. |

## Dependencies

`strict_firewall` for the firewall, and `cypher` for the restart. The role
applies both itself.

## What it does

The control node checks out the commit, gathers the packages that its lock file
names and checks their checksums. It fetches the model the same way. The host
gets the finished result and never needs the internet. A version that's already
there isn't built again, and older ones are removed.

The service runs as a user of its own that can't connect to anything. It says a
word in each mood before it listens, so a run that ends well means that she can
speak. The role restarts it if it's older than anything it reads, a renewed
certificate included. It reads the certificate only when it starts, so whatever
renews that in between has to restart `cypher-speech` too.

With `cypher_speech_learns` it may keep a list of numbers that describes the
owner's voice in `/var/lib/cypher-speech-owner`, which only the service can
read. The owner teaches it and has it forget on Cypher's page. Turning the
variable off again leaves that file there, unused, so forget the voice first or
delete the folder.

With `--check` it doesn't build. It says if there's something to put together.

## Example

```yaml
- hosts: cypher_speech
  roles:
    - role: cypher_speech
      vars:
        cypher_speech_source_repo: https://git.example.com/cypher/cypher.git
        cypher_speech_source_version: 0123456789abcdef0123456789abcdef01234567
        cypher_speech_voice: "{{ lookup('ansible.builtin.env', 'CYPHER_VOICE') }}"
        cypher_speech_token: "{{ vault_cypher_speech_token }}"
        cypher_speech_clients: [192.0.2.14]
        cypher_speech_tls_cert: /etc/cypher-speech-tls/speech.crt
        cypher_speech_tls_key: /etc/cypher-speech-tls/speech.key
```

In Cypher's own settings, `speech` then has this host's address, the same token
and the authority behind the certificate.

## Notes

- Whoever has the voice files can make anything sound like her. The role lets
  only root and the service read them.
- systemd's `MemoryDenyWriteExecute` stays off, as PyTorch writes code while it
  runs.
- The Molecule scenario uses a small stand-in, so it needs nothing from
  Cypher's repository. To test the real service, set `CYPHER_TEST_REPO`,
  `CYPHER_TEST_VERSION` and `CYPHER_TEST_VOICE`.
