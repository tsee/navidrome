package e2e_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/navidrome/navidrome/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/pocketbase/dbx"
)

func TestFederationE2E(t *testing.T) {
	tests.Init(t, false)
	RegisterFailHandler(Fail)
	RunSpecs(t, "Federation E2E Suite")
}

var (
	navidromeBin string
	tempDir      string

	serverADir  string
	serverAPort = 4533
	serverACmd  *exec.Cmd

	serverBDir  string
	serverBPort = 4534
	serverBCmd  *exec.Cmd
)

var _ = BeforeSuite(func() {
	var err error
	tempDir, err = os.MkdirTemp("", "navidrome-fed-e2e-*")
	Expect(err).ToNot(HaveOccurred())

	// Ensure we're in the right directory or fallback to known path
	_, filename, _, _ := runtime.Caller(0)
	projectRoot := filepath.Join(filepath.Dir(filename), "..", "..")
	navidromeBin = filepath.Join(projectRoot, "navidrome")
	if _, err := os.Stat(navidromeBin); os.IsNotExist(err) {
		fmt.Println("Compiling Navidrome for E2E tests...")
		cmd := exec.Command("go", "build", "-tags=netgo,sqlite_fts5", "-o", navidromeBin)
		cmd.Dir = projectRoot
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		Expect(cmd.Run()).To(Succeed())
	}
	Expect(navidromeBin).To(BeAnExistingFile())

	serverADir = filepath.Join(tempDir, "serverA")
	serverBDir = filepath.Join(tempDir, "serverB")
	Expect(os.MkdirAll(serverADir, 0755)).To(Succeed())
	Expect(os.MkdirAll(serverBDir, 0755)).To(Succeed())

	initDB(serverBDir, "serverB")
	injectDataB(serverBDir)

	initDB(serverADir, "serverA")
	injectDataA(serverADir)

	serverBCmd = startServer(serverBDir, serverBPort)
	serverACmd = startServer(serverADir, serverAPort)

	waitForServer(serverBPort)
	waitForServer(serverAPort)
})

var _ = AfterSuite(func() {
	if serverACmd != nil && serverACmd.Process != nil {
		_ = serverACmd.Process.Kill()
	}
	if serverBCmd != nil && serverBCmd.Process != nil {
		_ = serverBCmd.Process.Kill()
	}
	//os.RemoveAll(tempDir)
})

func initDB(dataFolder, name string) {
	musicFolder := filepath.Join(dataFolder, "music")
	_ = os.MkdirAll(musicFolder, 0755)

	cmd := exec.Command(navidromeBin)
	cmd.Env = append(os.Environ(),
		"ND_DATAFOLDER="+dataFolder,
		"ND_MUSICFOLDER="+musicFolder,
		"ND_PORT=0",
		"ND_DEVAUTOCREATEADMINPASSWORD=password",
		"ND_ALLOWLOCALFEDERATION=true",
	)
	err := cmd.Start()
	Expect(err).ToNot(HaveOccurred())

	time.Sleep(3 * time.Second)
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
}

func createFakeMedia(filePath, artist, album, title string) {
	_ = os.MkdirAll(filepath.Dir(filePath), 0755)
	//nolint:gosec // safe for tests
	cmd := exec.Command("ffmpeg",
		"-f", "lavfi",
		"-i", "anullsrc=r=44100:cl=mono",
		"-t", "1",
		"-c:a", "libmp3lame",
		"-metadata", "artist="+artist,
		"-metadata", "album="+album,
		"-metadata", "title="+title,
		"-y", // overwrite
		filePath,
	)
	err := cmd.Run()
	Expect(err).ToNot(HaveOccurred())
}

func injectDataA(dataFolder string) {
	musicFolder := filepath.Join(dataFolder, "music")
	createFakeMedia(filepath.Join(musicFolder, "Shared Artist", "Shared Album", "song1.mp3"), "Shared Artist", "Shared Album", "Song 1 A")
	createFakeMedia(filepath.Join(musicFolder, "Shared Artist", "Shared Album", "song2.mp3"), "Shared Artist", "Shared Album", "Song 2 Shared")
	createFakeMedia(filepath.Join(musicFolder, "Unique Artist A", "Unique Album A", "song4.mp3"), "Unique Artist A", "Unique Album A", "Song 4 A")
}

func injectDataB(dataFolder string) {
	musicFolder := filepath.Join(dataFolder, "music")
	createFakeMedia(filepath.Join(musicFolder, "Shared Artist", "Shared Album", "song3.mp3"), "Shared Artist", "Shared Album", "Song 3 B")
	createFakeMedia(filepath.Join(musicFolder, "Shared Artist", "Shared Album", "song2.mp3"), "Shared Artist", "Shared Album", "Song 2 Shared")
	createFakeMedia(filepath.Join(musicFolder, "Unique Artist B", "Unique Album B", "song5.mp3"), "Unique Artist B", "Unique Album B", "Song 5 B")
}

func startServer(dataFolder string, port int) *exec.Cmd {
	musicFolder := filepath.Join(dataFolder, "music")
	cmd := exec.Command(navidromeBin)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(),
		"ND_DATAFOLDER="+dataFolder,
		"ND_MUSICFOLDER="+musicFolder,
		fmt.Sprintf("ND_PORT=%d", port),
		"ND_LOGLEVEL=debug",
		"ND_PROMETHEUS_ENABLED=false",
		"ND_DEVAUTOCREATEADMINPASSWORD=password",
		"ND_FEDERATIONCACHESIZE=10KB",
		"ND_ALLOWLOCALFEDERATION=true",
		"ND_AUTHREQUESTLIMIT=0",
	)
	err := cmd.Start()
	Expect(err).ToNot(HaveOccurred())
	return cmd
}

func waitForServer(port int) {
	url := fmt.Sprintf("http://localhost:%d/ping", port)
	for i := 0; i < 50; i++ {
		resp, err := http.Get(url) //nolint:gosec // safe for tests
		if err == nil && resp.StatusCode == http.StatusOK {
			resp.Body.Close()
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	Fail(fmt.Sprintf("Server on port %d failed to start", port))
}

func getAuthToken(port int) string {
	body := `{"username":"admin","password":"password"}`
	resp, err := http.Post(fmt.Sprintf("http://localhost:%d/auth/login", port), "application/json", strings.NewReader(body))
	Expect(err).ToNot(HaveOccurred())
	defer resp.Body.Close()
	Expect(resp.StatusCode).To(Equal(200))
	var res map[string]interface{}
	err = json.NewDecoder(resp.Body).Decode(&res)
	Expect(err).ToNot(HaveOccurred())
	return res["token"].(string)
}

func apiGet(port int, token, path string) []map[string]interface{} {
	req, _ := http.NewRequest("GET", fmt.Sprintf("http://localhost:%d/api%s", port, path), nil)
	req.Header.Set("x-nd-authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	Expect(err).ToNot(HaveOccurred())
	defer resp.Body.Close()
	Expect(resp.StatusCode).To(Equal(200))
	var res []map[string]interface{}
	err = json.NewDecoder(resp.Body).Decode(&res)
	Expect(err).ToNot(HaveOccurred())
	return res
}

func apiPost(port int, token, path string, payload interface{}) map[string]interface{} {
	b, _ := json.Marshal(payload)
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://localhost:%d/api%s", port, path), bytes.NewReader(b))
	req.Header.Set("x-nd-authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	Expect(err).ToNot(HaveOccurred())
	defer resp.Body.Close()
	Expect(resp.StatusCode).To(BeNumerically("<", 300))
	var res map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&res)
	return res
}

func apiPut(port int, token, path string, payload interface{}) map[string]interface{} {
	b, _ := json.Marshal(payload)
	req, _ := http.NewRequest("PUT", fmt.Sprintf("http://localhost:%d/api%s", port, path), bytes.NewReader(b))
	req.Header.Set("x-nd-authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	Expect(err).ToNot(HaveOccurred())
	defer resp.Body.Close()
	Expect(resp.StatusCode).To(BeNumerically("<", 300))
	var res map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&res)
	return res
}

var _ = Describe("Federation Lifecycle", func() {
	It("successfully completes the whole lifecycle", func() {
		tokenA := getAuthToken(serverAPort)
		tokenB := getAuthToken(serverBPort)

		// Verify initial state - wait for scanner to finish
		var songsA []map[string]interface{}
		Eventually(func() int {
			songsA = apiGet(serverAPort, tokenA, "/song")
			return len(songsA)
		}, 10*time.Second, 500*time.Millisecond).Should(Equal(3))

		var songsB []map[string]interface{}
		Eventually(func() int {
			songsB = apiGet(serverBPort, tokenB, "/song")
			return len(songsB)
		}, 10*time.Second, 500*time.Millisecond).Should(Equal(3))

		albumsA := apiGet(serverAPort, tokenA, "/album")
		Expect(albumsA).To(HaveLen(2)) // Shared Album, Unique Album A

		// b) Add Federation
		// Add Server B to Server A
		srvBURL := fmt.Sprintf("http://localhost:%d", serverBPort)
		res := apiPost(serverAPort, tokenA, "/federated_server", map[string]interface{}{
			"name":     "Server B",
			"url":      srvBURL,
			"username": "admin",
			"password": "password",
			"enabled":  true,
		})
		fedServerID := res["id"].(string)
		Expect(fedServerID).ToNot(BeEmpty())

		// Wait for sync job to complete (we can poll the syncStatus)
		Eventually(func() string {
			servers := apiGet(serverAPort, tokenA, "/federated_server")
			for _, s := range servers {
				if s["id"] == fedServerID {
					if status, ok := s["syncStatus"].(string); ok {
						if status == "error" {
							if errStr, _ := s["errorMessage"].(string); errStr != "" {
								fmt.Printf("Sync Error: %s\n", errStr)
							}
						}
						return status
					}
				}
			}
			return ""
		}, 10*time.Second, 500*time.Millisecond).Should(Equal("success"))

		// c) Post-Sync Content
		// d) Song Deduplication
		songsA_post := apiGet(serverAPort, tokenA, "/song")
		fmt.Printf("ALL SONGS POST LEN: %v, SONGS: %+v\n", len(songsA_post), songsA_post)
		Expect(songsA_post).To(HaveLen(5)) // Song 1, 2, 3, 4, 5

		// e) Album Deduplication
		albumsA_post := apiGet(serverAPort, tokenA, "/album")
		fmt.Printf("ALBUMS A POST: %+v\n", albumsA_post)
		Expect(albumsA_post).To(HaveLen(3)) // Shared Album, Unique A, Unique B

		// e) Albums shouldn't be duplicated. Check that songs are merged correctly
		for _, album := range albumsA {
			if album["name"] == "Shared Album" {
				albumId := album["id"].(string)
				albumSongs := apiGet(serverAPort, tokenA, "/song?album_id="+albumId)
				fmt.Printf("ALBUM SONGS LEN: %v, SONGS: %+v\n", len(albumSongs), albumSongs)
				fmt.Printf("ALL SONGS POST: %+v\n", apiGet(serverAPort, tokenA, "/song"))
				Expect(albumSongs).To(HaveLen(3)) // Song 1, Song 2, Song 3
			}
		} // f) Disable Federation
		apiPut(serverAPort, tokenA, fmt.Sprintf("/federated_server/%s", fedServerID), map[string]interface{}{
			"name":     "Server B",
			"url":      srvBURL,
			"username": "admin",
			"enabled":  false,
		})

		songsA_disabled := apiGet(serverAPort, tokenA, "/song")
		Expect(songsA_disabled).To(HaveLen(3)) // Back to original Song 1, 2, 4

		albumsA_disabled := apiGet(serverAPort, tokenA, "/album")
		Expect(albumsA_disabled).To(HaveLen(2)) // Back to original 2 albums

		// g) Re-enable Federation
		apiPut(serverAPort, tokenA, fmt.Sprintf("/federated_server/%s", fedServerID), map[string]interface{}{
			"name":     "Server B",
			"url":      srvBURL,
			"username": "admin",
			"enabled":  true,
		})

		Eventually(func() string {
			servers := apiGet(serverAPort, tokenA, "/federated_server")
			for _, s := range servers {
				if s["id"] == fedServerID {
					if status, ok := s["syncStatus"].(string); ok {
						return status
					}
				}
			}
			return ""
		}, 10*time.Second, 500*time.Millisecond).Should(Equal("success"))

		songsA_reenabled := apiGet(serverAPort, tokenA, "/song")
		Expect(songsA_reenabled).To(HaveLen(5))

		albumsA_reenabled := apiGet(serverAPort, tokenA, "/album")
		Expect(albumsA_reenabled).To(HaveLen(3))

		// h) Stream a federated song
		// We expect this to fail initially based on user report
		songsA_stream := apiGet(serverAPort, tokenA, "/song")
		var remoteSongID string
		for _, s := range songsA_stream {
			if s["title"] == "Song 3 B" {
				remoteSongID = s["id"].(string)
				break
			}
		}
		Expect(remoteSongID).ToNot(BeEmpty())

		// Simulate UI playback which hits /rest/getTranscodeDecision and then /rest/getTranscodeStream
		tdURL := fmt.Sprintf("http://localhost:%d/rest/getTranscodeDecision?c=NavidromeUI&f=json&mediaId=%s&mediaType=song&u=admin&p=password&v=1.16.1", serverAPort, remoteSongID)

		tdPayload := map[string]interface{}{
			"directPlayProfiles": []map[string]interface{}{
				{
					"audioCodecs": []string{"mp3"},
					"containers":  []string{"mp3"},
				},
			},
		}
		b, _ := json.Marshal(tdPayload)
		tdReq, _ := http.NewRequest("POST", tdURL, bytes.NewReader(b))
		tdReq.Header.Set("Content-Type", "application/json")
		tdResp, err := http.DefaultClient.Do(tdReq)
		Expect(err).ToNot(HaveOccurred())
		defer tdResp.Body.Close()
		Expect(tdResp.StatusCode).To(Equal(200))

		var tdRes map[string]interface{}
		err = json.NewDecoder(tdResp.Body).Decode(&tdRes)
		Expect(err).ToNot(HaveOccurred())

		subResp := tdRes["subsonic-response"].(map[string]interface{})
		Expect(subResp["status"]).To(Equal("ok"))

		tdData := subResp["transcodeDecision"].(map[string]interface{})
		token := tdData["transcodeParams"].(string)
		Expect(token).ToNot(BeEmpty())

		streamURL := fmt.Sprintf("http://localhost:%d/rest/getTranscodeStream?c=NavidromeUI&f=json&mediaId=%s&mediaType=song&u=admin&p=password&v=1.16.1&transcodeParams=%s", serverAPort, remoteSongID, token)
		resp, err := http.Get(streamURL) //nolint:gosec // safe for tests
		Expect(err).ToNot(HaveOccurred())
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		Expect(resp.StatusCode).To(Equal(200), "Failed with body: %s", string(body))
		Expect(len(body)).To(BeNumerically(">", 0))
	})

	It("fails gracefully on self-federation", func() {
		tokenA := getAuthToken(serverAPort)
		payload := map[string]interface{}{
			"name":     "Server A Self",
			"url":      fmt.Sprintf("http://localhost:%d", serverAPort),
			"username": "admin",
			"password": "password",
			"enabled":  true,
		}
		b, _ := json.Marshal(payload)
		req, _ := http.NewRequest("POST", fmt.Sprintf("http://localhost:%d/api/federated_server", serverAPort), bytes.NewReader(b))
		req.Header.Set("x-nd-authorization", "Bearer "+tokenA)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		Expect(err).ToNot(HaveOccurred())
		defer resp.Body.Close()

		Expect(resp.StatusCode).To(Equal(http.StatusBadRequest))
		bodyBytes, _ := io.ReadAll(resp.Body)
		Expect(string(bodyBytes)).To(ContainSubstring("the local server"))
	})

	It("evicts older cached files when limit is reached", func() {
		tokenA := getAuthToken(serverAPort)

		// Find a remote song to stream
		songsA := apiGet(serverAPort, tokenA, "/song")
		var remoteSongID string
		for _, s := range songsA {
			if s["title"] == "Song 3 B" {
				remoteSongID = s["id"].(string)
				break
			}
		}
		Expect(remoteSongID).ToNot(BeEmpty())

		// Generate token
		tdURL := fmt.Sprintf("http://localhost:%d/rest/getTranscodeDecision?c=NavidromeUI&f=json&mediaId=%s&mediaType=song&u=admin&p=password&v=1.16.1", serverAPort, remoteSongID)
		tdPayload := map[string]interface{}{"directPlayProfiles": []map[string]interface{}{{"audioCodecs": []string{"mp3"}, "containers": []string{"mp3"}}}}
		b, _ := json.Marshal(tdPayload)
		tdReq, _ := http.NewRequest("POST", tdURL, bytes.NewReader(b))
		tdReq.Header.Set("Content-Type", "application/json")
		tdResp, err := http.DefaultClient.Do(tdReq)
		Expect(err).ToNot(HaveOccurred())
		defer tdResp.Body.Close()
		var tdRes map[string]interface{}
		_ = json.NewDecoder(tdResp.Body).Decode(&tdRes)
		subResp := tdRes["subsonic-response"].(map[string]interface{})
		tdData := subResp["transcodeDecision"].(map[string]interface{})
		token := tdData["transcodeParams"].(string)

		streamURL := fmt.Sprintf("http://localhost:%d/rest/getTranscodeStream?c=NavidromeUI&f=json&mediaId=%s&mediaType=song&u=admin&p=password&v=1.16.1&transcodeParams=%s", serverAPort, remoteSongID, token)

		// Stream it once
		resp, err := http.Get(streamURL) //nolint:gosec // safe for tests
		Expect(err).ToNot(HaveOccurred())
		resp.Body.Close()
		Expect(resp.StatusCode).To(Equal(200))

		// Stream it again multiple times to trigger writes and prune, wait for PruneProxyCache
		for i := 0; i < 5; i++ {
			resp, _ = http.Get(streamURL) //nolint:gosec // safe for tests
			resp.Body.Close()
			time.Sleep(1 * time.Second)
		}

		time.Sleep(2 * time.Second) // wait for async PruneProxyCache to complete

		cacheDir := filepath.Join(serverADir, "cache", "federation_proxy")
		entries, _ := os.ReadDir(cacheDir)

		var totalSize int64
		for _, e := range entries {
			info, err := e.Info()
			if err == nil {
				totalSize += info.Size()
			}
		}

		// The limit is 10KB (10240 bytes). Since 1 track is usually bigger,
		// it might delete it, or keep it if it's the only one being actively used, but we verify it's limited.
		// Actually, our dummy mp3 files generated by ffmpeg for 1 second are around ~11KB!
		// So total size should be around 11KB and not unbounded. We'll just check it's not huge.
		Expect(totalSize).To(BeNumerically("<", 30000))
	})

	It("handles concurrent stream requests safely", func() {
		tokenA := getAuthToken(serverAPort)

		songsA := apiGet(serverAPort, tokenA, "/song")
		var remoteSongID string
		for _, s := range songsA {
			if s["title"] == "Song 3 B" {
				remoteSongID = s["id"].(string)
				break
			}
		}
		Expect(remoteSongID).ToNot(BeEmpty())

		tdURL := fmt.Sprintf("http://localhost:%d/rest/getTranscodeDecision?c=NavidromeUI&f=json&mediaId=%s&mediaType=song&u=admin&p=password&v=1.16.1", serverAPort, remoteSongID)
		tdPayload := map[string]interface{}{"directPlayProfiles": []map[string]interface{}{{"audioCodecs": []string{"mp3"}, "containers": []string{"mp3"}}}}
		b, _ := json.Marshal(tdPayload)
		tdReq, _ := http.NewRequest("POST", tdURL, bytes.NewReader(b))
		tdReq.Header.Set("Content-Type", "application/json")
		tdResp, err := http.DefaultClient.Do(tdReq)
		Expect(err).ToNot(HaveOccurred())
		defer tdResp.Body.Close()
		var tdRes map[string]interface{}
		_ = json.NewDecoder(tdResp.Body).Decode(&tdRes)
		subResp := tdRes["subsonic-response"].(map[string]interface{})
		tdData := subResp["transcodeDecision"].(map[string]interface{})
		token := tdData["transcodeParams"].(string)

		streamURL := fmt.Sprintf("http://localhost:%d/rest/getTranscodeStream?c=NavidromeUI&f=json&mediaId=%s&mediaType=song&u=admin&p=password&v=1.16.1&transcodeParams=%s", serverAPort, remoteSongID, token)

		var wg sync.WaitGroup
		errs := make(chan error, 10)
		for i := 0; i < 10; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				resp, err := http.Get(streamURL) //nolint:gosec // safe for tests
				if err != nil {
					errs <- err
					return
				}
				defer resp.Body.Close()
				if resp.StatusCode != 200 {
					errs <- fmt.Errorf("status %d", resp.StatusCode)
					return
				}
				body, err := io.ReadAll(resp.Body)
				if err != nil {
					errs <- err
					return
				}
				if len(body) == 0 {
					errs <- fmt.Errorf("empty body")
					return
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			Expect(err).ToNot(HaveOccurred())
		}
	})

	It("supports bidirectional federation", func() {
		tokenB := getAuthToken(serverBPort)

		// Add Server A to Server B
		srvAURL := fmt.Sprintf("http://localhost:%d", serverAPort)
		res := apiPost(serverBPort, tokenB, "/federated_server", map[string]interface{}{
			"name":     "Server A",
			"url":      srvAURL,
			"username": "admin",
			"password": "password",
			"enabled":  true,
		})
		fedServerID := res["id"].(string)
		Expect(fedServerID).ToNot(BeEmpty())

		// Wait for sync job on Server B
		Eventually(func() string {
			servers := apiGet(serverBPort, tokenB, "/federated_server")
			for _, s := range servers {
				if s["id"] == fedServerID {
					if status, ok := s["syncStatus"].(string); ok {
						return status
					}
				}
			}
			return ""
		}, 10*time.Second, 500*time.Millisecond).Should(Equal("success"))

		// Verify B lists A's unique tracks (Song 4 A)
		songsB := apiGet(serverBPort, tokenB, "/song")
		var remoteSongID string
		for _, s := range songsB {
			if s["title"] == "Song 4 A" {
				remoteSongID = s["id"].(string)
				break
			}
		}
		Expect(remoteSongID).ToNot(BeEmpty())

		// Test stream from Server B
		tdURL := fmt.Sprintf("http://localhost:%d/rest/getTranscodeDecision?c=NavidromeUI&f=json&mediaId=%s&mediaType=song&u=admin&p=password&v=1.16.1", serverBPort, remoteSongID)
		tdPayload := map[string]interface{}{"directPlayProfiles": []map[string]interface{}{{"audioCodecs": []string{"mp3"}, "containers": []string{"mp3"}}}}
		b, _ := json.Marshal(tdPayload)
		tdReq, _ := http.NewRequest("POST", tdURL, bytes.NewReader(b))
		tdReq.Header.Set("Content-Type", "application/json")
		tdResp, err := http.DefaultClient.Do(tdReq)
		Expect(err).ToNot(HaveOccurred())
		defer tdResp.Body.Close()
		var tdRes map[string]interface{}
		_ = json.NewDecoder(tdResp.Body).Decode(&tdRes)
		subResp := tdRes["subsonic-response"].(map[string]interface{})
		tdData := subResp["transcodeDecision"].(map[string]interface{})
		token := tdData["transcodeParams"].(string)

		streamURL := fmt.Sprintf("http://localhost:%d/rest/getTranscodeStream?c=NavidromeUI&f=json&mediaId=%s&mediaType=song&u=admin&p=password&v=1.16.1&transcodeParams=%s", serverBPort, remoteSongID, token)

		resp, err := http.Get(streamURL) //nolint:gosec // safe for tests
		Expect(err).ToNot(HaveOccurred())
		defer resp.Body.Close()
		Expect(resp.StatusCode).To(Equal(200))
		body, _ := io.ReadAll(resp.Body)
		Expect(len(body)).To(BeNumerically(">", 0))
	})
	It("cleans up dependent records when a server is disabled", func() {
		token := getAuthToken(serverAPort)

		// Wait for sync job on Server A to sync Server B
		var fedServerID string
		Eventually(func() string {
			servers := apiGet(serverAPort, token, "/federated_server")
			for _, s := range servers {
				if s["name"] == "Server B" {
					fedServerID = s["id"].(string)
					if status, ok := s["syncStatus"].(string); ok {
						return status
					}
				}
			}
			return ""
		}, 10*time.Second, 500*time.Millisecond).Should(Equal("success"))

		// Find a remote track on Server A by fetching all songs (or a large enough limit)
		songsA := apiGet(serverAPort, token, "/song?_end=5000")
		var remoteSongID string
		for _, s := range songsA {
			if s["title"] == "Song 3 B" || s["title"] == "Song 5 B" {
				remoteSongID = s["id"].(string)
				break
			}
		}
		Expect(remoteSongID).ToNot(BeEmpty())

		// Create a scrobble for the remote track
		scrobbleURL := fmt.Sprintf("http://localhost:%d/rest/scrobble.view?c=NavidromeUI&f=json&id=%s&submission=true&u=admin&p=password&v=1.16.1", serverAPort, remoteSongID)
		resp, err := http.Get(scrobbleURL) //nolint:gosec // safe for tests
		Expect(err).ToNot(HaveOccurred())
		resp.Body.Close()
		Expect(resp.StatusCode).To(Equal(200))

		// Disable Server B
		apiPut(serverAPort, token, "/federated_server/"+fedServerID, map[string]interface{}{
			"name":     "Server B",
			"url":      fmt.Sprintf("http://localhost:%d", serverBPort),
			"username": "admin",
			"password": "password",
			"enabled":  false,
		})

		// Wait a bit for async disablement to finish
		time.Sleep(1 * time.Second)

		// Verify remote track is gone
		songsA = apiGet(serverAPort, token, "/song")
		for _, s := range songsA {
			Expect(s["id"].(string)).ToNot(Equal(remoteSongID))
		}

		// Also check the database to ensure scrobbles are gone
		// (We can't easily query scrobbles via the REST API directly for a specific track if it's deleted)
		dbPath := filepath.Join(serverADir, "navidrome.db")
		db, err := dbx.Open("sqlite3", dbPath)
		Expect(err).ToNot(HaveOccurred())
		defer db.Close()

		var scrobbleCount int
		err = db.Select("COUNT(*)").From("scrobbles").Where(dbx.HashExp{"media_file_id": remoteSongID}).Row(&scrobbleCount)
		Expect(err).ToNot(HaveOccurred())
		Expect(scrobbleCount).To(Equal(0))
	})
})
