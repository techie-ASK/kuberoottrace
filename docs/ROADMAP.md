# Roadmap

## Release candidate review

- Run hosted CI and the disposable Kind smoke test. Record the Kubernetes versions and host architectures actually tested.
- Review generated packages, checksum verification and offline report interoperability. Review the rule evidence and security boundaries before approving publication.

## After review

- Expand synthetic and disposable-cluster fixtures around unusual controller, network and storage configurations.
- Improve temporal correlation where timestamps give useful evidence and preserve explicit uncertainty otherwise.
- Use actual issue reports to decide which future checks and compatibility targets deserve sustained maintenance.
