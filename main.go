package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/manifoldco/promptui"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
)

func main() {
	kubeDir := filepath.Join(os.Getenv("HOME"), ".kube")
	files, err := os.ReadDir(kubeDir)
	if err != nil {
		log.Fatal(err)
	}

	var kubeConfigs []string
	for _, f := range files {
		if !f.IsDir() {
			kubeConfigs = append(kubeConfigs, filepath.Join(kubeDir, f.Name()))
		}
	}

	// Fuzzy select kubeconfig
	prompt := promptui.Select{
		Label: "🚀 Select kubeconfig",
		Items: kubeConfigs,
		Searcher: func(input string, index int) bool {
			item := kubeConfigs[index]
			name := filepath.Base(item)
			input = strings.ToLower(input)
			name = strings.ToLower(name)
			return strings.Contains(name, input)
		},
		StartInSearchMode: true,
	}

	i, _, err := prompt.Run()
	if err != nil {
		log.Fatal(err)
	}
	selectedConfig := kubeConfigs[i]
	fmt.Println("✅ Selected kubeconfig:", selectedConfig)

	// Build dynamic client
	config, err := clientcmd.BuildConfigFromFlags("", selectedConfig)
	if err != nil {
		log.Fatal(err)
	}
	dynClient, err := dynamic.NewForConfig(config)
	if err != nil {
		log.Fatal(err)
	}

	// Input minutes
	var minutes int
	fmt.Print("⏰ Show resources older than how many minutes? ")
	_, err = fmt.Scanf("%d", &minutes)
	if err != nil {
		log.Fatal(err)
	}
	cutoffDuration := time.Duration(minutes) * time.Minute

	// Define CR
	gvr := schema.GroupVersionResource{
		Group:    "webapp.aes.dev",
		Version:  "v1",
		Resource: "ingresses",
	}

	// List resources
	resList, err := dynClient.Resource(gvr).List(context.Background(), v1.ListOptions{})
	if err != nil {
		log.Fatal(err)
	}

	// Prepare items and compute max name length
	type itemInfo struct {
		Name string
		Ns   string
		Age  time.Duration
	}

	var displayItems []itemInfo
	maxLen := 0
	for _, item := range resList.Items {
		name := item.GetName()
		if name == "core" {
			continue
		}
		nsName := name + "-ns"
		age := time.Since(item.GetCreationTimestamp().Time)
		if age >= cutoffDuration {
			text := fmt.Sprintf("%s ", name)
			if len(text) > maxLen {
				maxLen = len(text)
			}
			displayItems = append(displayItems, itemInfo{
				Name: name,
				Ns:   nsName,
				Age:  age,
			})
		}
	}

	if len(displayItems) == 0 {
		fmt.Printf("😎 No resources found older than %d minutes.\n", minutes)
		return
	}

	// Print nicely aligned table
	for _, it := range displayItems {
		fmt.Printf("📄 - %-*s | age: %s\n", maxLen, fmt.Sprintf("%s ", it.Name), it.Age.Truncate(time.Second))
	}

	// Confirm deletion
	fmt.Print("🗑️   Delete above resources? (y/N): ")
	var confirm string
	fmt.Scanln(&confirm)
	if confirm != "y" && confirm != "Y" {
		fmt.Println("🚫 Aborted.")
		return
	}

	// Delete resources and namespaces
	for _, it := range displayItems {
		err := dynClient.Resource(gvr).Namespace("").Delete(context.Background(), it.Name, v1.DeleteOptions{})
		if err != nil {
			fmt.Printf("❌ Failed to delete resource %s: %v\n", it.Name, err)
		} else {
			fmt.Printf("✅ Deleted resource %s\n", it.Name)
		}

		err = dynClient.Resource(schema.GroupVersionResource{
			Group:    "",
			Version:  "v1",
			Resource: "namespaces",
		}).Delete(context.Background(), it.Ns, v1.DeleteOptions{})
		if err != nil {
			fmt.Printf("❌ Failed to delete namespace %s: %v\n", it.Ns, err)
		} else {
			fmt.Printf("✅ Deleted namespace %s\n", it.Ns)
		}
	}
}

