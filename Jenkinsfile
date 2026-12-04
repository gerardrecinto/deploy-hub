// Declarative pipeline for a service that ships through deploy-hub.
// Loads the shared library straight from this repo.
library identifier: 'deploy-hub@main', retriever: modernSCM([
    $class: 'GitSCMSource', remote: 'https://github.com/gerardrecinto/deploy-hub'])

pipeline {
    agent { label 'docker' }
    options { timeout(time: 2, unit: 'HOURS'); disableConcurrentBuilds() }
    environment {
        IMAGE_TAG = "${env.GIT_COMMIT.take(7)}"
        REGISTRY  = credentials('ecr-registry-url')
    }
    stages {
        stage('Test') {
            steps { sh 'go test ./... -race -count=1' }
        }
        stage('Image') {
            steps { sh 'docker build -t "$REGISTRY/hello:$IMAGE_TAG" . && docker push "$REGISTRY/hello:$IMAGE_TAG"' }
        }
        stage('Roll out') {
            when { branch 'main' }
            steps {
                // dev and staging go on their own; prod waits for an approval on the hub
                deployHub(hub: 'https://deploy-hub.internal', credentialsId: 'deploy-hub-token',
                          service: 'hello', image: 'hello', tag: env.IMAGE_TAG)
            }
        }
    }
}
