#!/bin/bash
set -e

echo "Building docksmith CLI..."
go build -o docksmith ./cmd/docksmith/

echo "Checking if python:3.11-alpine is imported..."
if ./docksmith images | grep -q 'python.*3.11-alpine'; then
    echo "Image already imported."
else
    echo "Downloading python:3.11-alpine..."
    docker pull python:3.11-alpine
    docker save python:3.11-alpine -o python-3.11-alpine.tar
    echo "Importing image..."
    ./docksmith import base python:3.11-alpine python-3.11-alpine.tar
    rm python-3.11-alpine.tar
fi

echo "Current images:"
./docksmith images

echo "Setup complete! Now do:"
echo "cd sample-app"
echo "sudo ../docksmith build -t myapp:latest ."
echo "sudo ../docksmith run myapp:latest"
