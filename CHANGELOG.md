# Changelog

## 0.1.0 (2026-12-29)


### ⚠ BREAKING CHANGES

* use Debian Policy paths for system installation

### Features

* add Debian package build ([07fb8b4](https://github.com/anton-dev-telecom/sim-registry/commit/07fb8b4d9a707fbdd9ed63366a1a3974a84f6960))
* add initial setup domain API ([f749396](https://github.com/anton-dev-telecom/sim-registry/commit/f7493962c680b8e47c5c63fd1bcacb536e32830d))
* add initial setup page to UI ([7b15b17](https://github.com/anton-dev-telecom/sim-registry/commit/7b15b17cf1bdcfc06fd93d0bccefa59a5948c77a))
* add internal/httpapi helpers ([28d03e8](https://github.com/anton-dev-telecom/sim-registry/commit/28d03e80ab43c60d070e6165763bc094230ffbca))
* add setup HTTP API and mode ([69565fb](https://github.com/anton-dev-telecom/sim-registry/commit/69565fb14e265c3860c2160b5ca880d39fd7ac8f))
* add setup state migration ([98276ff](https://github.com/anton-dev-telecom/sim-registry/commit/98276ffd7211865e1e11b049b0e924c030b317e4))
* add typed core errors and transaction helper ([c9c4765](https://github.com/anton-dev-telecom/sim-registry/commit/c9c47657ed77c92f09219122578a7f8cd79f4573))
* embed and display application version ([71fbfe5](https://github.com/anton-dev-telecom/sim-registry/commit/71fbfe55d0581847fcc63a6769155f1bf439546a))
* run migrations and select setup mode on startup ([f8d903b](https://github.com/anton-dev-telecom/sim-registry/commit/f8d903b72cae59212279f4baf06a44831beefd5d))
* **ui:** add application favicon ([6a22bcb](https://github.com/anton-dev-telecom/sim-registry/commit/6a22bcbe16dcbef76eef1c5fa66168804bd1f76c))
* use Debian Policy paths for system installation ([bfec6fd](https://github.com/anton-dev-telecom/sim-registry/commit/bfec6fde25970d738d29c1783e0546489c8d0ed5))


### Bug Fixes

* **cards:** clarify error when deleting a used catalog value ([46978b5](https://github.com/anton-dev-telecom/sim-registry/commit/46978b5f677c35f6d905fdbee882d55a92a37a83))
* **db:** distinguish missing rows from database errors ([0ef2dda](https://github.com/anton-dev-telecom/sim-registry/commit/0ef2dda161bcdbb369255393bfc9d7d6e72c1003))
* **db:** harden pool settings and scheduler shutdown ([7df62b9](https://github.com/anton-dev-telecom/sim-registry/commit/7df62b99db21ae621e9eb55efe9948aace8f2487))
* **db:** make logout and preview audit transactional ([a2e9ba2](https://github.com/anton-dev-telecom/sim-registry/commit/a2e9ba254f14b0fedda10071f46015a03b158516))
* **imports:** delete preview after successful apply ([06aa809](https://github.com/anton-dev-telecom/sim-registry/commit/06aa8095aadcbdc4a749684a3b447c54f694c18c))
* **ui:** add accessible label to refresh button ([d62d01f](https://github.com/anton-dev-telecom/sim-registry/commit/d62d01fd17edac2378330ea3058da18ea766cc36))
* **ui:** hide archive status without archive permission ([1c414f7](https://github.com/anton-dev-telecom/sim-registry/commit/1c414f735a5f26c21bb152bfb8e8dbb44b8e2409))
* use catalog dropdowns in card forms ([124d302](https://github.com/anton-dev-telecom/sim-registry/commit/124d3027eae9036618228eb7dfc1f0705a996ae9))


### Performance Improvements

* **cards:** avoid temp table when saving one card ([dcfa4ab](https://github.com/anton-dev-telecom/sim-registry/commit/dcfa4ab2d68496531a5b65bddd62aeb497a20218))
* **cards:** load bulk cards in one query ([cd16cdf](https://github.com/anton-dev-telecom/sim-registry/commit/cd16cdfacb8f198a3dc540bc98852b6f56baa053))
