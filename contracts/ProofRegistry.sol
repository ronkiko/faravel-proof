// SPDX-License-Identifier: MIT
pragma solidity 0.8.35;

/// @notice Records a digest's inclusion, not authorship or legal certification.
contract ProofRegistry {
    address public signer;
    struct Proof {
        uint64 timestamp;
        uint64 blockNumber;
    }
    mapping(bytes32 => Proof) public proofs;
    event Registered(bytes32 indexed digest, uint64 timestamp, uint64 blockNumber);

    constructor() {
        signer = msg.sender;
    }

    function register(bytes32 digest) external {
        require(msg.sender == signer, "signer only");
        require(digest != bytes32(0), "empty digest");
        require(proofs[digest].timestamp == 0, "already registered");
        proofs[digest] = Proof(uint64(block.timestamp), uint64(block.number));
        emit Registered(digest, uint64(block.timestamp), uint64(block.number));
    }
}
