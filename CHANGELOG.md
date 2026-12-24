# [1.1.0](https://github.com/think-root/threads-connector/compare/v1.0.0...v1.1.0) (2026-12-24)


### Features

* show the version in the start log ([61dfcdd](https://github.com/think-root/threads-connector/commit/61dfcddada0554cfb6c99265b3bee6c5c8df5549))

# 1.0.0 (2026-12-24)


### Bug Fixes

* **config:** add API_KEY validation ([9d20d3f](https://github.com/think-root/threads-connector/commit/9d20d3fc1defd451c8d48df2df6b57eadd0b7136))
* Implement retry logic for Threads API error Code 24 during media publishing. ([4113f1f](https://github.com/think-root/threads-connector/commit/4113f1fcf4197c1e91d4d8cc99830ff3541b0c3e))
* **logging:** remove trailing comma in log message ([2e243c8](https://github.com/think-root/threads-connector/commit/2e243c8968f88e087f1218df741f0b206dbacbc6))
* **posts:** count characters, not bytes, when splitting a text ([6fca234](https://github.com/think-root/threads-connector/commit/6fca234fde35046ab51873306aff94798aaadf8d))
* **server:** finish the running post before stopping ([438da1c](https://github.com/think-root/threads-connector/commit/438da1cd3e3c8a2fb6878f1fdaf9e5e7392c5dde))
* **threads:** do not log the full error body for attempts that will be retried ([f8f3c34](https://github.com/think-root/threads-connector/commit/f8f3c34632d4f425a685842dec8d590032e6e566))
* **threads:** retry transient API errors in both container creation and publish ([ee4aab7](https://github.com/think-root/threads-connector/commit/ee4aab74e65004375f3b70ca404c1486ec1f911b))


### Features

* Add `/threads/post/test` endpoint for publishing test posts and update README documentation. ([273ac93](https://github.com/think-root/threads-connector/commit/273ac9386289b8a739c337ce1e27570b8f095a13))
* **auth:** add API key authentication middleware ([07ce1a9](https://github.com/think-root/threads-connector/commit/07ce1a9e97ff351048b6aa269a69917ddb524e9a))
* **auth:** add token validation at startup ([d4b31fe](https://github.com/think-root/threads-connector/commit/d4b31fec035ed97088361822a5d24a83279565c1))
* **config:** add configuration loading ([238116a](https://github.com/think-root/threads-connector/commit/238116a6ea1aa2db9d4fd24792374680a5931994))
* **health:** add health check endpoint ([f7c2dd8](https://github.com/think-root/threads-connector/commit/f7c2dd89fe7e945e12f68e955a7ff7db4b6f3089))
* **logging:** add detailed logging for post processing and threads API calls ([bce3dec](https://github.com/think-root/threads-connector/commit/bce3decc214e6e7af1f603ebea0f7b4b505449fb))
* **server:** add health check endpoint ([7c9f63e](https://github.com/think-root/threads-connector/commit/7c9f63ec805efc597488b866c9932c78be6fbe02))
* **server:** add logging middleware for /threads/post ([8b69711](https://github.com/think-root/threads-connector/commit/8b69711431d95be018e6f4d4356dde42ecf2e159))
* **server:** add server implementation for threads connector ([ac66d1d](https://github.com/think-root/threads-connector/commit/ac66d1d2c202ff9d4bf58576a4d34aa0c8ef433e))
* **server:** add server initialization ([4b85a41](https://github.com/think-root/threads-connector/commit/4b85a41814a9fd8ad518bdedc1c82e7dc005b6b5))
* **threads:** add client for creating posts ([c442cee](https://github.com/think-root/threads-connector/commit/c442cee5e0599c1c2af59262a9857d891eab13f3))
* **threads:** add container readiness check ([b1de1c7](https://github.com/think-root/threads-connector/commit/b1de1c7a41cd89708d7b41bec311143dd92b726f))
* **threads:** refresh the access token automatically ([f5458c2](https://github.com/think-root/threads-connector/commit/f5458c2628a580dce4488a9a78a52c9b6afcee9d))
