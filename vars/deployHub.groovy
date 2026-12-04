// Usage in a Jenkinsfile:
//   deployHub(hub: 'https://hub.example.com', credentialsId: 'deploy-hub-token',
//             service: 'hello', image: 'hello', tag: env.GIT_COMMIT.take(7))
def call(Map cfg) {
    return new org.deployhub.Rollout(this, cfg).run()
}
